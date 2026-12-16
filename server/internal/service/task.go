package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"qr-task2/internal/model"
	"qr-task2/internal/store"
)

var ErrInsufficient = errors.New("余额不足")

type TaskService struct {
	Store *store.Store
	Cfg   *AppConfig
	// Wake, when set, starts a dispatch round right away after a task goes back in the queue.
	Wake func()
	// OnVerifying, when set, wakes the verification watcher immediately after a device sends the SMS.
	OnVerifying func(taskID int64)
}

func (ts *TaskService) wake() {
	if ts.Wake != nil {
		ts.Wake()
	}
}

// SubmitTasks creates tasks from URLs, freezing one credit for each.
// All tasks are created in one transaction: either every URL is accepted or none.
func (ts *TaskService) SubmitTasks(ctx context.Context, cardID int64, urls []string) ([]int64, error) {
	cfg := ts.Cfg.Get()
	tx, err := ts.Store.BeginTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	ids := make([]int64, 0, len(urls))

	for _, u := range urls {
		t := &model.Task{
			TaskNo:    GenerateTaskNo(),
			CardID:    cardID,
			SourceURL: u,
			Status:    model.TaskPending,
			MaxRetry:  cfg.MaxRetry,
		}
		if err := ts.Store.CreateTask(ctx, tx, t); err != nil {
			return nil, fmt.Errorf("create task: %w", err)
		}
		if err := ts.Store.FreezeOne(ctx, tx, cardID, t.ID); err != nil {
			if errors.Is(err, store.ErrNoBalance) {
				return nil, ErrInsufficient
			}
			return nil, fmt.Errorf("freeze: %w", err)
		}
		evt := &model.TaskEvent{TaskID: t.ID, ToStatus: model.TaskPending, ActorType: "client"}
		if err := ts.Store.InsertTaskEvent(ctx, tx, evt); err != nil {
			return nil, fmt.Errorf("event: %w", err)
		}
		ids = append(ids, t.ID)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return ids, nil
}

// HandleAck moves an assigned task to sending once its device confirms it.
// Returns false when the ack is refused (lease expired or task not assigned to this device).
func (ts *TaskService) HandleAck(ctx context.Context, deviceID, taskID int64) (bool, error) {
	tx, err := ts.Store.BeginTx(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	ok, err := ts.Store.AckTask(ctx, tx, taskID, deviceID)
	if err != nil || !ok {
		return false, err
	}
	evt := &model.TaskEvent{TaskID: taskID, FromStatus: model.TaskAssigned, ToStatus: model.TaskSending,
		ActorType: "device", ActorID: &deviceID, DeviceID: &deviceID}
	if err := ts.Store.InsertTaskEvent(ctx, tx, evt); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// HandleResult processes a device's send result.
// Every send attempt counts toward the SIM's daily and total usage, success or not.
func (ts *TaskService) HandleResult(ctx context.Context, deviceID, taskID int64, success bool, errMsg string) error {
	cfg := ts.Cfg.Get()
	task, err := ts.Store.GetTaskByID(ctx, taskID)
	if err != nil {
		return err
	}
	if task.DeviceID == nil || *task.DeviceID != deviceID {
		return fmt.Errorf("task %d is not assigned to device %d", taskID, deviceID)
	}
	if task.Status != model.TaskSending {
		return nil // duplicate or late result; already handled
	}

	tx, err := ts.Store.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	detail := map[string]any{}
	if errMsg != "" {
		detail["error"] = errMsg
	}

	if success {
		ok, err := ts.Store.TransitionTask(ctx, tx, taskID, model.TaskSending, model.TaskVerifying)
		if err != nil || !ok {
			return err
		}
		_ = ts.Store.InsertTaskEvent(ctx, tx, &model.TaskEvent{TaskID: taskID, FromStatus: model.TaskSending,
			ToStatus: model.TaskVerifying, ActorType: "device", ActorID: &deviceID, SimID: task.SimID, DeviceID: task.DeviceID})
	} else if task.Attempt < task.MaxRetry {
		ok, err := ts.Store.RetryTask(ctx, tx, taskID, time.Now().Add(cfg.TaskExpire()), errMsg)
		if err != nil || !ok {
			return err
		}
		detail["retry"] = task.Attempt + 1
		_ = ts.Store.InsertTaskEvent(ctx, tx, &model.TaskEvent{TaskID: taskID, FromStatus: model.TaskSending,
			ToStatus: model.TaskQueued, ActorType: "device", ActorID: &deviceID, SimID: task.SimID, DeviceID: task.DeviceID, Detail: jsonRaw(detail)})
	} else {
		ok, err := ts.Store.FinishTask(ctx, tx, taskID, model.TaskSending, model.TaskFailed, errMsg)
		if err != nil || !ok {
			return err
		}
		if err := ts.Store.ReleaseOne(ctx, tx, task.CardID, taskID); err != nil {
			return fmt.Errorf("release: %w", err)
		}
		_ = ts.Store.InsertTaskEvent(ctx, tx, &model.TaskEvent{TaskID: taskID, FromStatus: model.TaskSending,
			ToStatus: model.TaskFailed, ActorType: "device", ActorID: &deviceID, SimID: task.SimID, DeviceID: task.DeviceID, Detail: jsonRaw(detail)})
	}

	if task.SimID != nil {
		fused, err := ts.Store.RecordSimUsage(ctx, tx, *task.SimID, success, cfg.FuseThreshold, cfg.FuseDuration())
		if err != nil {
			return fmt.Errorf("sim usage: %w", err)
		}
		if fused {
			slog.Warn("sim fused", "sim", *task.SimID, "minutes", cfg.FuseDurationMinutes)
			_ = ts.Store.InsertDeviceEventTx(ctx, tx, deviceID, task.SimID, "sim_fused",
				map[string]any{"fail_streak": cfg.FuseThreshold, "minutes": cfg.FuseDurationMinutes})
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if success {
		if ts.OnVerifying != nil {
			ts.OnVerifying(taskID)
		}
	} else {
		ts.wake() // a retry is queued; hand it to another card now
	}
	return nil
}

// CancelTask cancels an unfinished task and releases its frozen credit.
func (ts *TaskService) CancelTask(ctx context.Context, taskID int64, adminID int64) error {
	tx, err := ts.Store.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	ok, prev, cardID, err := ts.Store.CancelTask(ctx, tx, taskID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("任务当前状态为「%s」，不能取消", model.TaskStatusLabel(prev))
	}
	if err := ts.Store.ReleaseOne(ctx, tx, cardID, taskID); err != nil {
		return fmt.Errorf("release: %w", err)
	}
	_ = ts.Store.InsertTaskEvent(ctx, tx, &model.TaskEvent{TaskID: taskID, FromStatus: prev,
		ToStatus: model.TaskCancelled, ActorType: "admin", ActorID: &adminID})
	return tx.Commit(ctx)
}

// RetryTask puts a failed or expired task back in the queue, freezing a credit again.
func (ts *TaskService) RetryTask(ctx context.Context, taskID int64, adminID int64) error {
	cfg := ts.Cfg.Get()
	tx, err := ts.Store.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	ok, prev, next, cardID, err := ts.Store.RequeueTask(ctx, tx, taskID, time.Now().Add(cfg.TaskExpire()))
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("任务当前状态为「%s」，只能重试失败或过期的任务", model.TaskStatusLabel(prev))
	}
	if err := ts.Store.FreezeOne(ctx, tx, cardID, taskID); err != nil {
		if errors.Is(err, store.ErrNoBalance) {
			return errors.New("该卡密余额不足，无法重试")
		}
		return err
	}
	_ = ts.Store.InsertTaskEvent(ctx, tx, &model.TaskEvent{TaskID: taskID, FromStatus: prev,
		ToStatus: next, ActorType: "admin", ActorID: &adminID})
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	ts.wake()
	return nil
}
