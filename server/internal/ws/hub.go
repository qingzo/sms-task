package ws

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Protocol timings; see docs/设备通信协议.md.
const (
	pingInterval = 30 * time.Second  // server → device ping
	readTimeout  = 120 * time.Second // no frame (message or pong) for this long → disconnect
	writeTimeout = 10 * time.Second
	sendBuffer   = 64
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// Hub manages all device WebSocket connections.
type Hub struct {
	mu    sync.RWMutex
	conns map[int64]*Conn // deviceID → current connection

	OnConnect    func(deviceID int64, ip string)
	OnHeartbeat  func(deviceID int64, ip string, data json.RawMessage)
	OnAck        func(deviceID int64, taskID int64) bool // true = accepted, the device may send
	OnResult     func(deviceID int64, taskID int64, success bool, errMsg string)
	OnSims       func(deviceID int64, sims json.RawMessage)
	OnDisconnect func(deviceID int64)
}

type Conn struct {
	DeviceID int64
	IP       string
	ws       *websocket.Conn
	send     chan []byte
	closed   bool // guarded by hub.mu
	hub      *Hub
}

func NewHub() *Hub {
	return &Hub{conns: make(map[int64]*Conn)}
}

func (h *Hub) Upgrade(w http.ResponseWriter, r *http.Request, deviceID int64) error {
	wsConn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return err
	}
	c := &Conn{
		DeviceID: deviceID,
		IP:       clientIP(r),
		ws:       wsConn,
		send:     make(chan []byte, sendBuffer),
		hub:      h,
	}

	h.mu.Lock()
	// A phone that reconnects replaces its old connection.
	if old, ok := h.conns[deviceID]; ok {
		h.closeLocked(old)
	}
	h.conns[deviceID] = c
	h.mu.Unlock()

	go c.writePump()
	go c.readPump()

	slog.Info("ws: device connected", "device_id", deviceID, "ip", c.IP)
	if h.OnConnect != nil {
		h.OnConnect(deviceID, c.IP)
	}
	c.sendJSON(map[string]any{"type": "welcome", "device_id": deviceID, "server_time": time.Now().Unix()})
	return nil
}

// Push sends a message to a device. Returns false when the device has no live connection.
func (h *Hub) Push(deviceID int64, msg any) bool {
	data, err := json.Marshal(msg)
	if err != nil {
		slog.Error("ws: marshal push", "err", err)
		return false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	c, ok := h.conns[deviceID]
	if !ok || c.closed {
		return false
	}
	select {
	case c.send <- data:
		return true
	default:
		slog.Warn("ws: send buffer full", "device_id", deviceID)
		return false
	}
}

// Kick closes a device's live connection, if any.
func (h *Hub) Kick(deviceID int64) {
	h.mu.Lock()
	if c, ok := h.conns[deviceID]; ok {
		h.closeLocked(c)
	}
	h.mu.Unlock()
}

func (h *Hub) IsOnline(deviceID int64) bool {
	h.mu.RLock()
	_, ok := h.conns[deviceID]
	h.mu.RUnlock()
	return ok
}

// closeLocked shuts a connection's send side. Caller holds h.mu.
func (h *Hub) closeLocked(c *Conn) {
	if !c.closed {
		c.closed = true
		close(c.send)
	}
}

// release is called when a connection's read loop ends. It only marks the
// device offline if this connection is still the current one; a connection
// that was replaced by a reconnect must not knock the new one out.
func (h *Hub) release(c *Conn) {
	h.mu.Lock()
	current := h.conns[c.DeviceID] == c
	if current {
		delete(h.conns, c.DeviceID)
	}
	h.closeLocked(c)
	h.mu.Unlock()

	if current {
		slog.Info("ws: device disconnected", "device_id", c.DeviceID)
		if h.OnDisconnect != nil {
			h.OnDisconnect(c.DeviceID)
		}
	}
}

// ── Conn read/write pumps ──

func (c *Conn) sendJSON(v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	c.hub.mu.RLock()
	defer c.hub.mu.RUnlock()
	if c.closed {
		return
	}
	select {
	case c.send <- data:
	default:
	}
}

func (c *Conn) readPump() {
	defer func() {
		c.hub.release(c)
		c.ws.Close()
	}()
	c.ws.SetReadLimit(64 * 1024)
	_ = c.ws.SetReadDeadline(time.Now().Add(readTimeout))
	c.ws.SetPongHandler(func(string) error {
		return c.ws.SetReadDeadline(time.Now().Add(readTimeout))
	})
	for {
		_, data, err := c.ws.ReadMessage()
		if err != nil {
			return
		}
		_ = c.ws.SetReadDeadline(time.Now().Add(readTimeout))
		c.handleMessage(data)
	}
}

func (c *Conn) writePump() {
	ticker := time.NewTicker(pingInterval)
	defer func() {
		ticker.Stop()
		c.ws.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.ws.SetWriteDeadline(time.Now().Add(writeTimeout))
			if !ok {
				_ = c.ws.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "replaced"))
				return
			}
			if err := c.ws.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.ws.SetWriteDeadline(time.Now().Add(writeTimeout))
			if err := c.ws.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

type wsMessage struct {
	Type    string          `json:"type"`
	TaskID  int64           `json:"task_id,omitempty"`
	Success bool            `json:"success,omitempty"`
	Error   string          `json:"error,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
	Sims    json.RawMessage `json:"sims,omitempty"`
}

func (c *Conn) handleMessage(data []byte) {
	var msg wsMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		slog.Warn("ws: bad message", "device_id", c.DeviceID, "err", err)
		c.sendJSON(map[string]any{"type": "error", "error": "invalid json"})
		return
	}
	h := c.hub
	switch msg.Type {
	case "heartbeat":
		if h.OnHeartbeat != nil {
			h.OnHeartbeat(c.DeviceID, c.IP, msg.Data)
		}
		c.sendJSON(map[string]any{"type": "heartbeat_ack", "server_time": time.Now().Unix()})
	case "ack":
		// The device must wait for ok=true before sending: a late ack is refused
		// because the task may already have been handed to another SIM.
		ok := h.OnAck != nil && h.OnAck(c.DeviceID, msg.TaskID)
		c.sendJSON(map[string]any{"type": "ack_result", "task_id": msg.TaskID, "ok": ok})
	case "result":
		if h.OnResult != nil {
			h.OnResult(c.DeviceID, msg.TaskID, msg.Success, msg.Error)
		}
		c.sendJSON(map[string]any{"type": "result_ack", "task_id": msg.TaskID})
	case "sims":
		if h.OnSims != nil {
			h.OnSims(c.DeviceID, msg.Sims)
		}
	default:
		slog.Warn("ws: unknown type", "type", msg.Type, "device_id", c.DeviceID)
		c.sendJSON(map[string]any{"type": "error", "error": "unknown type: " + msg.Type})
	}
}

// clientIP prefers the proxy headers set by nginx, falling back to the socket address.
func clientIP(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
		return ip
	}
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		return strings.TrimSpace(strings.Split(fwd, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
