// Command simulator imitates phones running the sending app, so the dispatch
// flow can be tested without real devices. It follows docs/设备通信协议.md and
// doubles as a reference client for the app team.
//
//	go run ./cmd/simulator -n 3 -fail 0.1
//
// It logs in as admin, applies to join for each phone and approves it,
// connects over WebSocket, reports SIMs, heartbeats, and answers every task.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var (
	server   = flag.String("server", "http://localhost:8080", "server base URL")
	user     = flag.String("user", "admin", "admin username")
	pass     = flag.String("pass", "admin123", "admin password")
	phones   = flag.Int("n", 2, "number of phones")
	simsPer  = flag.Int("sims", 2, "SIM cards per phone")
	failRate = flag.Float64("fail", 0.1, "probability a send fails")
	sendTime = flag.Duration("send", 1500*time.Millisecond, "time to send one SMS")
	noPhone  = flag.Bool("nophone", false, "report SIMs without number/ICCID, like a card that cannot read its number")
)

type envelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

func call(method, path, token string, body any, out any) error {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, *server+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var env envelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return err
	}
	if env.Code != 0 {
		return fmt.Errorf("%s %s: %d %s", method, path, env.Code, env.Msg)
	}
	if out != nil {
		return json.Unmarshal(env.Data, out)
	}
	return nil
}

func main() {
	flag.Parse()

	var login struct{ Token string }
	if err := call("POST", "/api/admin/login", "", map[string]string{"username": *user, "password": *pass}, &login); err != nil {
		log.Fatal("admin login: ", err)
	}

	var wg sync.WaitGroup
	for i := 1; i <= *phones; i++ {
		name := fmt.Sprintf("模拟机-%02d", i)
		token := enroll(login.Token, name, fmt.Sprintf("simulator-%d-%02d", time.Now().UnixNano(), i))
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			runPhone(name, token, i)
		}(i)
	}
	wg.Wait()
}

type enrollReply struct {
	Status   string `json:"status"`
	PairCode string `json:"pair_code"`
	Token    string `json:"token"`
}

// enroll does what the app does on first launch: apply, show the pair code, and
// poll until approved. The simulator then plays the admin and approves itself.
func enroll(adminToken, name, deviceKey string) string {
	req := map[string]string{"device_key": deviceKey, "model": "Simulator", "app_version": "sim-1.0"}
	var r enrollReply
	if err := call("POST", "/api/device/enroll", "", req, &r); err != nil {
		log.Fatal("enroll: ", err)
	}
	log.Printf("[%s] waiting for approval, pair code %s", name, r.PairCode)

	var waiting []struct {
		ID       int64  `json:"id"`
		PairCode string `json:"pair_code"`
	}
	if err := call("GET", "/api/admin/enrollments", adminToken, nil, &waiting); err != nil {
		log.Fatal("list enrollments: ", err)
	}
	for _, e := range waiting {
		if e.PairCode == r.PairCode {
			if err := call("POST", fmt.Sprintf("/api/admin/enrollments/%d/approve", e.ID), adminToken,
				map[string]string{"name": name}, nil); err != nil {
				log.Fatal("approve: ", err)
			}
		}
	}

	for r.Status != "approved" {
		time.Sleep(3 * time.Second) // the app polls on this interval
		if err := call("POST", "/api/device/enroll", "", req, &r); err != nil {
			log.Fatal("enroll: ", err)
		}
		if r.Status == "rejected" {
			log.Fatalf("[%s] rejected", name)
		}
	}
	return r.Token
}

var carriers = []struct{ name, prefix string }{{"中国移动", "138"}, {"中国联通", "186"}, {"中国电信", "189"}}

func runPhone(name string, token string, idx int) {
	sims := make([]map[string]any, *simsPer)
	for s := range sims {
		c := carriers[(idx+s)%len(carriers)]
		if *noPhone {
			sims[s] = map[string]any{"slot": s, "phone": "", "iccid": "", "carrier": ""}
			continue
		}
		sims[s] = map[string]any{
			"slot": s, "phone": fmt.Sprintf("%s%04d%04d", c.prefix, idx, s+1000),
			"iccid": fmt.Sprintf("8986%016d", idx*100+s), "carrier": c.name,
		}
	}

	u, _ := url.Parse(*server)
	u.Scheme = strings.Replace(u.Scheme, "http", "ws", 1)
	u.Path = "/ws/device"
	u.RawQuery = "token=" + url.QueryEscape(token)

	for {
		if err := session(name, u.String(), sims); err != nil {
			log.Printf("[%s] disconnected: %v, reconnecting in 3s", name, err)
		}
		time.Sleep(3 * time.Second)
	}
}

func session(name, wsURL string, sims []map[string]any) error {
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	log.Printf("[%s] connected", name)

	var wmu sync.Mutex
	send := func(v any) error {
		wmu.Lock()
		defer wmu.Unlock()
		return conn.WriteJSON(v)
	}

	// 1. Report SIM cards right after connecting.
	if err := send(map[string]any{"type": "sims", "sims": sims}); err != nil {
		return err
	}

	// 2. Heartbeat every 30 seconds.
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				_ = send(map[string]any{"type": "heartbeat", "data": map[string]any{
					"app_version": "sim-1.0", "battery": 60 + rand.IntN(40), "signal": 2 + rand.IntN(3),
				}})
			}
		}
	}()

	// 3. Answer tasks: ack at once, send only after the server accepts the ack,
	//    then report the result.
	type taskMsg struct {
		TaskID   int64  `json:"task_id"`
		TaskNo   string `json:"task_no"`
		SimSlot  int    `json:"sim_slot"`
		SimPhone string `json:"sim_phone"`
	}
	waiting := map[int64]taskMsg{} // acked, waiting for ack_result
	for {
		var msg struct {
			Type   string  `json:"type"`
			Data   taskMsg `json:"data"`
			TaskID int64   `json:"task_id"`
			OK     bool    `json:"ok"`
		}
		if err := conn.ReadJSON(&msg); err != nil {
			return err
		}
		switch msg.Type {
		case "task":
			t := msg.Data
			log.Printf("[%s] task %s on slot %d (%s)", name, t.TaskNo, t.SimSlot, t.SimPhone)
			waiting[t.TaskID] = t
			if err := send(map[string]any{"type": "ack", "task_id": t.TaskID}); err != nil {
				return err
			}
		case "ack_result":
			t, ok := waiting[msg.TaskID]
			delete(waiting, msg.TaskID)
			if !ok {
				continue
			}
			if !msg.OK {
				log.Printf("[%s] task %s ack refused, not sending", name, t.TaskNo)
				continue
			}
			go func() {
				time.Sleep(*sendTime) // the real app sends the SMS here
				ok := rand.Float64() >= *failRate
				res := map[string]any{"type": "result", "task_id": t.TaskID, "success": ok}
				if !ok {
					res["error"] = []string{"号码无效", "网络超时", "运营商拦截"}[rand.IntN(3)]
				}
				_ = send(res)
				log.Printf("[%s] task %s → success=%v", name, t.TaskNo, ok)
			}()
		}
	}
}
