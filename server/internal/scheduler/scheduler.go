package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"sync"
	"time"

	"qr-task2/internal/model"
	"qr-task2/internal/parser"
	"qr-task2/internal/service"
	"qr-task2/internal/store"
)

const (
	parseConcurrency   = 8
	parseTimeout       = 30 * time.Second
	parseRetryCooldown = 5 * time.Second
	pendingTimeout     = 10 * time.Minute
)

type Scheduler struct {
	Store      *store.Store
	Dispatcher *service.Dispatcher
	Cfg        *service.AppConfig

	parsing     sync.Map // taskID -> struct{}
	retryAfter  sync.Map // taskID -> time.Time (cooldown after transient parse error)
	verifying   sync.Map // taskID -> chan struct{} (active verification watchers)
	parseSem    chan struct{}
	proxyPicker parser.ProxyPicker
}

// NotifyVerifying wakes the active verification watcher for taskID once the phone finishes sending SMS.
func (s *Scheduler) NotifyVerifying(taskID int64) {
	if v, ok := s.verifying.Load(taskID); ok {
		ch := v.(chan struct{})
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// Start launches all background loops. Call with a cancellable context.
func (s *Scheduler) Start(ctx context.Context) {
	if s.parseSem == nil {
		s.parseSem = make(chan struct{}, parseConcurrency)
	}
	s.dailyReset(ctx) // catch up if the server was down at midnight
	go s.loop(ctx, time.Second, s.parsePending)
	go s.Dispatcher.Run(ctx, 2*time.Second)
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
	s.failStalePending(ctx)
	s.expireTasks(ctx)
	s.expireLeases(ctx)
	s.failStaleSending(ctx)
	s.failStaleVerifying(ctx)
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
	if pruned, err := s.Store.PruneParserLogs(ctx, time.Now().AddDate(0, 0, -30)); err != nil {
		slog.Error("daily reset: prune parser logs", "err", err)
	} else if pruned > 0 {
		slog.Info("pruned old parser logs", "count", pruned)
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

// parsePending fetches pending tasks and parses them concurrently (up to parseConcurrency).
func (s *Scheduler) parsePending(ctx context.Context) {
	tasks, err := s.Store.GetPendingTasks(ctx, 50)
	if err != nil {
		slog.Error("parse pending: fetch", "err", err)
		return
	}
	if len(tasks) == 0 {
		return
	}
	if s.parseSem == nil {
		s.parseSem = make(chan struct{}, parseConcurrency)
	}

	now := time.Now()
	for _, t := range tasks {
		if until, ok := s.retryAfter.Load(t.ID); ok && now.Before(until.(time.Time)) {
			continue
		}
		if _, loaded := s.parsing.LoadOrStore(t.ID, struct{}{}); loaded {
			continue
		}
		select {
		case s.parseSem <- struct{}{}:
		default:
			s.parsing.Delete(t.ID)
			return
		}
		task := t
		go func() {
			defer func() {
				<-s.parseSem
				s.parsing.Delete(task.ID)
			}()
			s.parseOne(ctx, task)
		}()
	}
}

func (s *Scheduler) parseOne(ctx context.Context, t model.Task) {
	proxyURL := s.proxyPicker.Pick(s.Cfg.Get().ParserProxies)
	onStep := func(l parser.StepLog) {
		logCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if err := s.Store.InsertParserLog(logCtx, &model.ParserLog{
			TaskID:     t.ID,
			Step:       l.Step,
			Attempt:    l.Attempt,
			Proxy:      l.Proxy,
			HTTPStatus: l.HTTPStatus,
			LatencyMs:  l.LatencyMs,
			Payload:    l.Payload,
			Error:      l.Error,
		}); err != nil {
			slog.Warn("insert parser log failed", "task", t.ID, "step", l.Step, "err", err)
		}
	}
	parseCtx, cancel := context.WithTimeout(ctx, parseTimeout)
	client := &parser.Client{ProxyURL: proxyURL, TaskID: t.ID, OnStep: onStep}
	res, err := client.Parse(parseCtx, t.SourceURL)
	cancel()

	if err != nil {
		var pe *parser.Error
		if !errors.As(err, &pe) {
			s.retryAfter.Store(t.ID, time.Now().Add(parseRetryCooldown))
			slog.Warn("parse link transient error", "task", t.ID, "proxy", parser.MaskProxyURL(proxyURL), "err", err)
			return
		}
		s.retryAfter.Delete(t.ID)

		tx, txErr := s.Store.BeginTx(ctx)
		if txErr != nil {
			slog.Error("parse fail: begin tx", "task", t.ID, "err", txErr)
			return
		}
		ok, txErr := s.Store.FinishTask(ctx, tx, t.ID, model.TaskPending, model.TaskFailed, pe.Reason)
		if txErr != nil || !ok {
			_ = tx.Rollback(ctx)
			if txErr != nil {
				slog.Error("parse fail: finish", "task", t.ID, "err", txErr)
			}
			return
		}
		if txErr := s.Store.ReleaseOne(ctx, tx, t.CardID, t.ID); txErr != nil {
			_ = tx.Rollback(ctx)
			slog.Error("parse fail: release", "task", t.ID, "err", txErr)
			return
		}
		_ = s.Store.InsertTaskEvent(ctx, tx, &model.TaskEvent{
			TaskID: t.ID, FromStatus: model.TaskPending, ToStatus: model.TaskFailed,
			ActorType: "system", Detail: store.RawJSON(map[string]any{"error": pe.Reason}),
		})
		if txErr := tx.Commit(ctx); txErr != nil {
			slog.Error("parse fail: commit", "task", t.ID, "err", txErr)
			return
		}
		slog.Info("task parse failed", "task", t.ID, "reason", pe.Reason)
		return
	}

	s.retryAfter.Delete(t.ID)
	expireAt := time.Now().Add(s.Cfg.Get().TaskExpire())
	tx, txErr := s.Store.BeginTx(ctx)
	if txErr != nil {
		res.Session.Close()
		slog.Error("parse ok: begin tx", "task", t.ID, "err", txErr)
		return
	}
	ok, txErr := s.Store.SetParsed(ctx, tx, t.ID, res.Phone, res.Content, expireAt)
	if txErr != nil || !ok {
		_ = tx.Rollback(ctx)
		res.Session.Close()
		if txErr != nil {
			slog.Error("parse ok: set parsed", "task", t.ID, "err", txErr)
		}
		return
	}
	_ = s.Store.InsertTaskEvent(ctx, tx, &model.TaskEvent{
		TaskID: t.ID, FromStatus: model.TaskPending, ToStatus: model.TaskQueued,
		ActorType: "system", Detail: store.RawJSON(map[string]any{"phone": res.Phone}),
	})
	if txErr := tx.Commit(ctx); txErr != nil {
		res.Session.Close()
		slog.Error("parse ok: commit", "task", t.ID, "err", txErr)
		return
	}
	slog.Info("task parsed and queued", "task", t.ID, "has_session", res.Session != nil)
	s.Dispatcher.Wake()

	if res.Session != nil {
		go s.watchVerification(ctx, t.ID, res.Session)
	}
}

// watchVerification holds the __Host-GAPS session while the phone sends the SMS,
// then polls YDtwf (for up to verify_timeout_seconds) and calls wcuxue.
// Task success and billing settlement happen ONLY when YDtwf=[2] and wcuxue succeeds;
// timeout, session invalidation, or wcuxue failure fails the task and refunds the credit.
func (s *Scheduler) watchVerification(rootCtx context.Context, taskID int64, sess *parser.Session) {
	wakeCh := make(chan struct{}, 1)
	s.verifying.Store(taskID, wakeCh)
	defer s.verifying.Delete(taskID)

	// Phase 1: Wait for the phone to finish sending SMS (task enters verifying).
	for {
		t, err := s.Store.GetTaskByID(rootCtx, taskID)
		if err == nil {
			if t.Status == model.TaskVerifying {
				break
			}
			if t.Status == model.TaskCancelled || t.Status == model.TaskFailed ||
				t.Status == model.TaskExpired || t.Status == model.TaskSuccess {
				sess.Close()
				slog.Info("verification watcher exited before sending", "task", taskID, "status", t.Status)
				return
			}
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-rootCtx.Done():
			timer.Stop()
			sess.Close()
			return
		case <-wakeCh:
			timer.Stop()
		case <-timer.C:
		}
	}

	// Phase 2: SMS sent — start Google YDtwf backoff ladder with configured verify timeout.
	timeout := s.Cfg.Get().VerifyTimeout()
	vctx, cancel := context.WithTimeout(rootCtx, timeout)
	defer cancel()

	slog.Info("verification poll started", "task", taskID, "timeout_s", int(timeout.Seconds()), "proxy", sess.ProxyLabel())

	shouldStop := func(c context.Context) bool {
		t, err := s.Store.GetTaskByID(c, taskID)
		if err != nil {
			return false
		}
		return t.Status != model.TaskVerifying
	}

	rep := sess.WaitAndComplete(vctx, shouldStop, nil)
	if rep.Status == parser.VerifyAborted {
		slog.Info("verification poll aborted", "task", taskID, "polls", rep.Polls)
		return
	}

	detail := map[string]any{
		"verify":    string(rep.Status),
		"elapsed_s": math.Round(rep.Elapsed.Seconds()*10) / 10,
		"polls":     rep.Polls,
	}
	if rep.Errors > 0 {
		detail["errors"] = rep.Errors
	}
	if rep.LastHTTP > 0 {
		detail["last_http"] = rep.LastHTTP
	}
	if rep.LastPayload != "" {
		detail["last_payload"] = rep.LastPayload
	}
	if rep.LastError != "" {
		detail["last_error"] = rep.LastError
	}
	if rep.WcuxueStatus > 0 {
		detail["wcuxue_http"] = rep.WcuxueStatus
	}
	if rep.WcuxueError != "" {
		detail["wcuxue_error"] = rep.WcuxueError
	}

	var succeeded bool
	var failReason string
	switch {
	case rep.Status == parser.VerifyOK && rep.WcuxueError == "":
		succeeded = true
	case rep.Status == parser.VerifyOK && rep.WcuxueError != "":
		detail["verify"] = "wcuxue_failed"
		failReason = "Google 验证收尾失败"
	case rep.Status == parser.VerifyInvalid:
		failReason = "Google 验证会话失效"
	default:
		failReason = "Google 验证超时"
	}
	if !succeeded {
		detail["error"] = failReason
	}

	s.finishVerification(rootCtx, taskID, succeeded, failReason, detail)
	slog.Info("verification poll finished",
		"task", taskID,
		"status", rep.Status,
		"succeeded", succeeded,
		"polls", rep.Polls,
		"errors", rep.Errors,
		"last_http", rep.LastHTTP,
		"last_payload", rep.LastPayload,
		"last_error", rep.LastError,
		"wcuxue_http", rep.WcuxueStatus,
		"wcuxue_error", rep.WcuxueError,
		"elapsed_s", detail["elapsed_s"],
	)
}

func (s *Scheduler) finishVerification(rootCtx context.Context, taskID int64, succeeded bool, failReason string, detail map[string]any) {
	if rootCtx.Err() != nil {
		return
	}
	recCtx, recCancel := context.WithTimeout(rootCtx, 5*time.Second)
	defer recCancel()

	task, err := s.Store.GetTaskByID(recCtx, taskID)
	if err != nil {
		slog.Error("verify finish: get task", "task", taskID, "err", err)
		return
	}
	tx, err := s.Store.BeginTx(recCtx)
	if err != nil {
		slog.Error("verify finish: begin tx", "task", taskID, "err", err)
		return
	}
	defer tx.Rollback(recCtx)

	toStatus := model.TaskFailed
	if succeeded {
		toStatus = model.TaskSuccess
	}
	ok, err := s.Store.FinishTask(recCtx, tx, taskID, model.TaskVerifying, toStatus, failReason)
	if err != nil || !ok {
		if err != nil {
			slog.Error("verify finish: update task", "task", taskID, "err", err)
		}
		return
	}
	if succeeded {
		if err := s.Store.SettleOne(recCtx, tx, task.CardID, taskID); err != nil {
			slog.Error("verify finish: settle", "task", taskID, "err", err)
			return
		}
	} else {
		if err := s.Store.ReleaseOne(recCtx, tx, task.CardID, taskID); err != nil {
			slog.Error("verify finish: release", "task", taskID, "err", err)
			return
		}
	}
	_ = s.Store.InsertTaskEvent(recCtx, tx, &model.TaskEvent{
		TaskID: taskID, FromStatus: model.TaskVerifying, ToStatus: toStatus,
		ActorType: "system", SimID: task.SimID, DeviceID: task.DeviceID,
		Detail: store.RawJSON(detail),
	})
	if err := tx.Commit(recCtx); err != nil {
		slog.Error("verify finish: commit", "task", taskID, "err", err)
	}
}

// failStaleVerifying refunds verifying tasks whose watcher is gone (e.g. after a server restart)
// or that somehow outlived verify_timeout_seconds + 1m.
func (s *Scheduler) failStaleVerifying(ctx context.Context) {
	tasks, err := s.Store.ListVerifyingTasks(ctx)
	if err != nil {
		slog.Error("list verifying tasks", "err", err)
		return
	}
	if len(tasks) == 0 {
		return
	}
	now := time.Now()
	hardLimit := s.Cfg.Get().VerifyTimeout() + time.Minute
	failed := 0
	for _, t := range tasks {
		_, active := s.verifying.Load(t.ID)
		var reason string
		if !active && now.Sub(t.UpdatedAt) > 15*time.Second {
			reason = "验证会话已中断"
		} else if now.Sub(t.UpdatedAt) > hardLimit {
			reason = "Google 验证超时"
		} else {
			continue
		}

		tx, err := s.Store.BeginTx(ctx)
		if err != nil {
			slog.Error("stale verifying: begin tx", "task", t.ID, "err", err)
			continue
		}
		ok, err := s.Store.FinishTask(ctx, tx, t.ID, model.TaskVerifying, model.TaskFailed, reason)
		if err != nil || !ok {
			_ = tx.Rollback(ctx)
			continue
		}
		if err := s.Store.ReleaseOne(ctx, tx, t.CardID, t.ID); err != nil {
			_ = tx.Rollback(ctx)
			slog.Error("stale verifying: release", "task", t.ID, "err", err)
			continue
		}
		_ = s.Store.InsertTaskEvent(ctx, tx, &model.TaskEvent{
			TaskID: t.ID, FromStatus: model.TaskVerifying, ToStatus: model.TaskFailed,
			ActorType: "system", SimID: t.SimID, DeviceID: t.DeviceID,
			Detail: store.RawJSON(map[string]any{"error": reason}),
		})
		if err := tx.Commit(ctx); err != nil {
			slog.Error("stale verifying: commit", "task", t.ID, "err", err)
			continue
		}
		failed++
	}
	if failed > 0 {
		slog.Warn("stale verifying tasks failed", "count", failed)
	}
}

// failStalePending fails pending tasks that exceeded pendingTimeout and refunds their credit.
func (s *Scheduler) failStalePending(ctx context.Context) {
	stale, err := s.Store.StalePending(ctx, time.Now().Add(-pendingTimeout))
	if err != nil {
		slog.Error("stale pending", "err", err)
		return
	}
	const reason = "链接解析超时"
	failed := 0
	for _, t := range stale {
		tx, err := s.Store.BeginTx(ctx)
		if err != nil {
			slog.Error("stale pending: begin tx", "task", t.ID, "err", err)
			continue
		}
		ok, err := s.Store.FinishTask(ctx, tx, t.ID, model.TaskPending, model.TaskFailed, reason)
		if err != nil || !ok {
			_ = tx.Rollback(ctx)
			continue
		}
		if err := s.Store.ReleaseOne(ctx, tx, t.CardID, t.ID); err != nil {
			_ = tx.Rollback(ctx)
			slog.Error("stale pending: release", "task", t.ID, "err", err)
			continue
		}
		_ = s.Store.InsertTaskEvent(ctx, tx, &model.TaskEvent{
			TaskID: t.ID, FromStatus: model.TaskPending, ToStatus: model.TaskFailed,
			ActorType: "system", Detail: store.RawJSON(map[string]any{"error": reason}),
		})
		if err := tx.Commit(ctx); err != nil {
			slog.Error("stale pending: commit", "task", t.ID, "err", err)
			continue
		}
		s.retryAfter.Delete(t.ID)
		failed++
	}
	if failed > 0 {
		slog.Warn("pending tasks timed out", "count", failed)
	}
}
