package scheduler

import (
	"context"
	"log/slog"
	"time"

	"qr-task2/internal/model"
	"qr-task2/internal/service"
	"qr-task2/internal/store"
)

type Scheduler struct {
	Store      *store.Store
	Dispatcher *service.Dispatcher
	Cfg        *service.AppConfig
}

// Start launches all background loops. Call with a cancellable context.
func (s *Scheduler) Start(ctx context.Context) {
	s.dailyReset(ctx) // catch up if the server was down at midnight
	go s.loop(ctx, 2*time.Second, s.Dispatcher.RunOnce)
	go s.loop(ctx, 5*time.Second, s.housekeeping)
	go s.loop(ctx, 15*time.Second, s.checkHeartbeats)
	go s.loop(ctx, time.Minute, s.dailyReset)
	slog.Info("scheduler started")
}

func (s *Scheduler) loop(ctx context.Context, every time.Duration, fn func(context.Context)) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			fn(ctx)
		}
	}
}

func (s *Scheduler) housekeeping(ctx context.Context) {
	s.expireTasks(ctx)
	s.expireLeases(ctx)
	s.failStaleSending(ctx)
	if n, err := s.Store.RecoverFusedSims(ctx); err != nil {
		slog.Error("recover fused sims", "err", err)
	} else if n > 0 {
		slog.Info("fused sims recovered", "count", n)
	}
	if n, err := s.Store.ExpireCards(ctx); err != nil {
		slog.Error("expire cards", "err", err)
	} else if n > 0 {
		slog.Info("cards expired", "count", n)
	}
	if _, err := s.Store.CleanupEnrollments(ctx); err != nil {
		slog.Error("cleanup enrollments", "err", err)
	}
}

// expireTasks ends queued tasks that no SIM picked up in time and refunds their credit.
func (s *Scheduler) expireTasks(ctx context.Context) {
	expired, err := s.Store.ExpireTasks(ctx)
	if err != nil {
		slog.Error("expire tasks", "err", err)
		return
	}
	for _, t := range expired {
		tx, err := s.Store.BeginTx(ctx)
		if err != nil {
			slog.Error("expire: begin tx", "task", t.ID, "err", err)
			continue
		}
		if err := s.Store.ReleaseOne(ctx, tx, t.CardID, t.ID); err != nil {
			_ = tx.Rollback(ctx)
			slog.Error("release expired", "task", t.ID, "err", err)
			continue
		}
		_ = s.Store.InsertTaskEvent(ctx, tx, &model.TaskEvent{TaskID: t.ID, FromStatus: model.TaskQueued,
			ToStatus: model.TaskExpired, ActorType: "system"})
		if err := tx.Commit(ctx); err != nil {
			slog.Error("commit expire", "task", t.ID, "err", err)
		}
	}
	if len(expired) > 0 {
		slog.Info("expired tasks", "count", len(expired))
	}
}

// expireLeases re-queues tasks whose device did not confirm within the ack timeout.
func (s *Scheduler) expireLeases(ctx context.Context) {
	returned, err := s.Store.ExpireLeases(ctx)
	if err != nil {
		slog.Error("expire leases", "err", err)
		return
	}
	for _, t := range returned {
		tx, err := s.Store.BeginTx(ctx)
		if err != nil {
			continue
		}
		_ = s.Store.InsertTaskEvent(ctx, tx, &model.TaskEvent{TaskID: t.ID, FromStatus: model.TaskAssigned,
			ToStatus: model.TaskQueued, ActorType: "system", SimID: t.SimID, DeviceID: t.DeviceID})
		_ = tx.Commit(ctx)
	}
	if len(returned) > 0 {
		slog.Info("lease expired, returned to queue", "count", len(returned))
	}
}

func (s *Scheduler) checkHeartbeats(ctx context.Context) {
	stale, err := s.Store.GetStaleDevices(ctx, s.Cfg.Get().HeartbeatTimeout())
	if err != nil {
		slog.Error("stale devices", "err", err)
		return
	}
	for _, d := range stale {
		_ = s.Store.SetDeviceOffline(ctx, d.ID)
		_ = s.Store.InsertDeviceEvent(ctx, d.ID, nil, "offline", map[string]any{"reason": "heartbeat_timeout"})
		n, _ := s.Store.ReturnDeviceTasks(ctx, d.ID)
		slog.Warn("device heartbeat timeout", "device", d.Name, "returned_tasks", n)
	}
}

// dailyReset zeroes every SIM's daily count once per business day.
func (s *Scheduler) dailyReset(ctx context.Context) {
	today := store.TodayKey()
	if s.Store.GetSettingInt(ctx, "last_daily_reset", 0) == today {
		return
	}
	n, err := s.Store.ResetDailySent(ctx)
	if err != nil {
		slog.Error("daily reset", "err", err)
		return
	}
	if err := s.Store.PutSettings(ctx, map[string]int{"last_daily_reset": today}, 0); err != nil {
		slog.Error("daily reset: save marker", "err", err)
	}
	slog.Info("daily sent reset", "sims", n, "day", today)
}

// sendingTimeout bounds how long a confirmed task may wait for the device's result.
const sendingTimeout = 10 * time.Minute

// failStaleSending fails confirmed tasks whose device never reported back and refunds the credit.
func (s *Scheduler) failStaleSending(ctx context.Context) {
	stale, err := s.Store.FailStaleSending(ctx, sendingTimeout)
	if err != nil {
		slog.Error("fail stale sending", "err", err)
		return
	}
	for _, t := range stale {
		tx, err := s.Store.BeginTx(ctx)
		if err != nil {
			continue
		}
		if err := s.Store.ReleaseOne(ctx, tx, t.CardID, t.ID); err != nil {
			_ = tx.Rollback(ctx)
			slog.Error("release stale sending", "task", t.ID, "err", err)
			continue
		}
		_ = s.Store.InsertTaskEvent(ctx, tx, &model.TaskEvent{TaskID: t.ID, FromStatus: model.TaskSending,
			ToStatus: model.TaskFailed, ActorType: "system", SimID: t.SimID, DeviceID: t.DeviceID,
			Detail: store.RawJSON(map[string]any{"error": "设备未回报发送结果"})})
		if err := tx.Commit(ctx); err != nil {
			slog.Error("commit stale sending", "task", t.ID, "err", err)
		}
	}
	if len(stale) > 0 {
		slog.Warn("sending timed out, failed", "count", len(stale))
	}
}
