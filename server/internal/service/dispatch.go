package service

import (
	"context"
	"log/slog"
	"math"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"qr-task2/internal/model"
	"qr-task2/internal/store"
)

type Dispatcher struct {
	Store    *store.Store
	PushFunc func(deviceID int64, msg any) bool // injected by ws hub; false = not connected
	Cfg      *AppConfig

	wakeOnce sync.Once
	wake     chan struct{}
}

func (d *Dispatcher) wakeups() chan struct{} {
	d.wakeOnce.Do(func() { d.wake = make(chan struct{}, 1) })
	return d.wake
}

// Wake asks for a dispatch round now instead of at the next tick, e.g. right after a task is queued.
func (d *Dispatcher) Wake() {
	select {
	case d.wakeups() <- struct{}{}:
	default: // a round is already pending
	}
}

// Run dispatches every interval and whenever Wake is called, until ctx ends.
func (d *Dispatcher) Run(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-d.wakeups():
		}
		d.RunOnce(ctx)
	}
}

// RunOnce picks queued tasks and assigns them to available SIMs.
func (d *Dispatcher) RunOnce(ctx context.Context) {
	tasks, err := d.Store.GetQueuedTasks(ctx, 50)
	if err != nil {
		slog.Error("dispatch: get queued", "err", err)
		return
	}
	if len(tasks) == 0 {
		return
	}

	cfg := d.Cfg.Get()
	sims, err := d.Store.GetAvailableSims(ctx, cfg.SendInterval())
	if err != nil {
		slog.Error("dispatch: get sims", "err", err)
		return
	}
	if len(sims) == 0 {
		return
	}

	// Retries should land on a different SIM; look up where each retried task already went.
	var retried []int64
	for _, t := range tasks {
		if t.Attempt > 0 {
			retried = append(retried, t.ID)
		}
	}
	tried, err := d.Store.TriedSims(ctx, retried)
	if err != nil {
		slog.Error("dispatch: tried sims", "err", err)
	}

	// A SIM handles one task at a time, so each SIM is used at most once per round.
	used := map[int64]bool{}

	for _, task := range tasks {
		best := d.pickSim(sims, used, task, tried[task.ID])
		if best == nil {
			break // every available SIM is taken this round
		}
		used[best.ID] = true

		leaseUntil := time.Now().Add(cfg.AckTimeout())
		tx, err := d.Store.BeginTx(ctx)
		if err != nil {
			slog.Error("dispatch: begin tx", "err", err)
			continue
		}
		ok, err := d.Store.AssignTask(ctx, tx, task.ID, best.ID, best.DeviceID, leaseUntil)
		if err != nil || !ok {
			_ = tx.Rollback(ctx)
			continue
		}
		evt := &model.TaskEvent{
			TaskID: task.ID, FromStatus: model.TaskQueued, ToStatus: model.TaskAssigned,
			ActorType: "system", SimID: &best.ID, DeviceID: &best.DeviceID,
		}
		_ = d.Store.InsertTaskEvent(ctx, tx, evt)
		if err := tx.Commit(ctx); err != nil {
			slog.Error("dispatch: commit", "err", err)
			continue
		}

		// If the push fails the lease expires after the ack timeout and the task is re-queued.
		if d.PushFunc != nil {
			pushed := d.PushFunc(best.DeviceID, map[string]any{
				"type": "task",
				"data": map[string]any{
					"task_id":      task.ID,
					"task_no":      task.TaskNo,
					"target_phone": task.TargetPhone,
					"content":      task.Content,
					"source_url":   task.SourceURL,
					"sim_slot":     best.Slot,
					"sim_phone":    best.PhoneNumber,
					"ack_timeout":  cfg.AckTimeoutSeconds,
				},
			})
			if !pushed {
				slog.Warn("dispatch: device not connected", "task", task.ID, "device", best.DeviceID)
			}
		}
		slog.Info("dispatched", "task", task.ID, "sim", best.PhoneNumber, "device", best.DeviceID)
	}
}

func (d *Dispatcher) pickSim(sims []model.Sim, used map[int64]bool, task model.Task, tried map[int64]bool) *model.Sim {
	var best *model.Sim
	bestScore := math.Inf(-1)
	for i := range sims {
		s := &sims[i]
		if used[s.ID] {
			continue
		}
		score := scoreSim(s, task)
		if tried[s.ID] {
			// Outweighs every other factor, so a SIM that already handled this
			// task is reused only when no other SIM is free.
			score -= 10000
		}
		if score > bestScore {
			bestScore = score
			best = s
		}
	}
	return best
}

// scoreSim ranks an eligible SIM; hard limits are already filtered in SQL.
func scoreSim(s *model.Sim, task model.Task) float64 {
	score := 0.0

	// Never used → highest priority
	if s.TotalSent == 0 {
		score += 1000
	}

	// Lighter load today → higher
	score += 100 * (1 - float64(s.SentToday)/math.Max(float64(s.DailyLimit), 1))

	// Rotation: longer since last send → higher (caps at 50 minutes)
	if s.LastSentAt != nil {
		score += math.Min(time.Since(*s.LastSentAt).Minutes(), 50)
	} else {
		score += 50
	}

	// Same carrier as the target number delivers more reliably
	simCarrier := normalizeCarrier(s.Carrier)
	if simCarrier == "" {
		simCarrier = CarrierOf(s.PhoneNumber)
	}
	if c := CarrierOf(task.TargetPhone); c != "" && c == simCarrier {
		score += 30
	}

	// Recently failing SIMs are pushed back before the fuse trips
	score -= float64(s.FailStreak) * 20

	// Jitter breaks ties so load spreads across devices
	return score + rand.Float64()
}

// CarrierOf returns 移动/联通/电信/广电 from a mainland mobile number prefix.
func CarrierOf(phone string) string {
	phone = strings.TrimPrefix(strings.TrimPrefix(phone, "+86"), "86")
	if len(phone) != 11 || phone[0] != '1' {
		return ""
	}
	switch p := phone[:3]; p {
	case "134", "135", "136", "137", "138", "139", "147", "148", "150", "151", "152",
		"157", "158", "159", "165", "172", "178", "182", "183", "184", "187", "188",
		"195", "197", "198":
		return "移动"
	case "130", "131", "132", "145", "146", "155", "156", "166", "167", "171", "175",
		"176", "185", "186", "196":
		return "联通"
	case "133", "149", "153", "173", "174", "177", "180", "181", "189", "190", "191",
		"193", "199":
		return "电信"
	case "192":
		return "广电"
	}
	return ""
}

func normalizeCarrier(s string) string {
	u := strings.ToUpper(s)
	switch {
	case strings.Contains(s, "移动") || strings.Contains(u, "CMCC") || strings.Contains(u, "MOBILE"):
		return "移动"
	case strings.Contains(s, "联通") || strings.Contains(u, "CUCC") || strings.Contains(u, "UNICOM"):
		return "联通"
	case strings.Contains(s, "电信") || strings.Contains(u, "CTCC") || strings.Contains(u, "TELECOM"):
		return "电信"
	case strings.Contains(s, "广电") || strings.Contains(u, "CBN"):
		return "广电"
	}
	return ""
}
