package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"qr-task2/internal/model"
)

func (s *Store) CreateTask(ctx context.Context, tx pgx.Tx, t *model.Task) error {
	return tx.QueryRow(ctx,
		`INSERT INTO tasks (task_no, card_id, source_url, target_phone, content, status, priority, max_retry, expire_at, idempotency_key)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id, created_at`,
		t.TaskNo, t.CardID, t.SourceURL, t.TargetPhone, t.Content, t.Status, t.Priority, t.MaxRetry, t.ExpireAt, nilIfEmpty(t.IdempotencyKey),
	).Scan(&t.ID, &t.CreatedAt)
}

func (s *Store) GetTaskByID(ctx context.Context, id int64) (*model.Task, error) {
	return s.scanTask(s.Pool.QueryRow(ctx,
		`SELECT `+taskCols+` FROM tasks WHERE id=$1`, id))
}

func (s *Store) TransitionTask(ctx context.Context, tx pgx.Tx, taskID int64, from, to string) (bool, error) {
	tag, err := tx.Exec(ctx,
		`UPDATE tasks SET status=$1, updated_at=NOW() WHERE id=$2 AND status=$3`,
		to, taskID, from)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) AssignTask(ctx context.Context, tx pgx.Tx, taskID, simID, deviceID int64, leaseUntil time.Time) (bool, error) {
	tag, err := tx.Exec(ctx,
		`UPDATE tasks SET status='assigned', sim_id=$1, device_id=$2, lease_until=$3, updated_at=NOW()
		 WHERE id=$4 AND status='queued'`,
		simID, deviceID, leaseUntil, taskID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) AckTask(ctx context.Context, tx pgx.Tx, taskID, deviceID int64) (bool, error) {
	tag, err := tx.Exec(ctx,
		`UPDATE tasks SET status='sending', lease_until=NULL, updated_at=NOW()
		 WHERE id=$1 AND status='assigned' AND device_id=$2`, taskID, deviceID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) FinishTask(ctx context.Context, tx pgx.Tx, taskID int64, fromStatus, toStatus, failReason string) (bool, error) {
	now := time.Now()
	tag, err := tx.Exec(ctx,
		`UPDATE tasks SET status=$1, finished_at=$2, fail_reason=$3, updated_at=$2
		 WHERE id=$4 AND status=$5`,
		toStatus, now, nilIfEmpty(failReason), taskID, fromStatus)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// RetryTask re-queues a task whose send failed, for an automatic retry on another SIM.
// The frozen credit stays frozen.
func (s *Store) RetryTask(ctx context.Context, tx pgx.Tx, taskID int64, expireAt time.Time, reason string) (bool, error) {
	tag, err := tx.Exec(ctx,
		`UPDATE tasks SET status='queued', attempt=attempt+1, sim_id=NULL, device_id=NULL,
		  lease_until=NULL, expire_at=$1, fail_reason=$2, updated_at=NOW()
		 WHERE id=$3 AND status='sending'`,
		expireAt, nilIfEmpty(reason), taskID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// RequeueTask puts a failed or expired task back in the queue (or pending if link
// parsing never succeeded) with a fresh retry budget. Returns the previous status,
// the new status, and the card so the caller can freeze a credit again.
func (s *Store) RequeueTask(ctx context.Context, tx pgx.Tx, taskID int64, expireAt time.Time) (bool, string, string, int64, error) {
	var prev string
	var cardID int64
	if err := tx.QueryRow(ctx, `SELECT status, card_id FROM tasks WHERE id=$1 FOR UPDATE`, taskID).Scan(&prev, &cardID); err != nil {
		return false, "", "", 0, err
	}
	if prev != model.TaskFailed && prev != model.TaskExpired {
		return false, prev, "", cardID, nil
	}
	var next string
	err := tx.QueryRow(ctx,
		`UPDATE tasks
		 SET status = CASE WHEN COALESCE(target_phone,'') = '' THEN 'pending' ELSE 'queued' END,
		     attempt = 0, sim_id = NULL, device_id = NULL, lease_until = NULL,
		     finished_at = NULL, fail_reason = NULL,
		     expire_at = CASE WHEN COALESCE(target_phone,'') = '' THEN NULL ELSE $1 END,
		     updated_at = NOW()
		 WHERE id = $2
		 RETURNING status`, expireAt, taskID).Scan(&next)
	return err == nil, prev, next, cardID, err
}

// CancelTask cancels a task that has not reached a device's sending step yet.
func (s *Store) CancelTask(ctx context.Context, tx pgx.Tx, taskID int64) (bool, string, int64, error) {
	var prev string
	var cardID int64
	if err := tx.QueryRow(ctx, `SELECT status, card_id FROM tasks WHERE id=$1 FOR UPDATE`, taskID).Scan(&prev, &cardID); err != nil {
		return false, "", 0, err
	}
	if prev != model.TaskPending && prev != model.TaskQueued && prev != model.TaskAssigned {
		return false, prev, cardID, nil
	}
	_, err := tx.Exec(ctx,
		`UPDATE tasks SET status='cancelled', finished_at=NOW(), lease_until=NULL, updated_at=NOW() WHERE id=$1`, taskID)
	return err == nil, prev, cardID, err
}

// ── Queries ──

func (s *Store) ListTasks(ctx context.Context, page model.Page, status, search string, cardID int64) (*model.PageResult[model.Task], error) {
	where := "WHERE 1=1"
	args := []any{}
	n := 0
	if status != "" {
		n++
		where += fmt.Sprintf(" AND status=$%d", n)
		args = append(args, status)
	}
	if search != "" {
		n++
		where += fmt.Sprintf(" AND (task_no ILIKE $%d OR source_url ILIKE $%d OR target_phone ILIKE $%d)", n, n, n)
		args = append(args, "%"+search+"%")
	}
	if cardID > 0 {
		n++
		where += fmt.Sprintf(" AND card_id=$%d", n)
		args = append(args, cardID)
	}

	var total int64
	err := s.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM tasks "+where, args...).Scan(&total)
	if err != nil {
		return nil, err
	}

	offset := page.Offset()
	q := fmt.Sprintf(
		`SELECT `+taskCols+` FROM tasks %s ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d`, where, n+1, n+2)
	args = append(args, page.Size, offset)

	rows, err := s.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.Task{}
	for rows.Next() {
		t, err := s.scanTaskRow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *t)
	}
	return &model.PageResult[model.Task]{Items: items, Total: total, Page: page.Page, Size: page.Size}, nil
}

func (s *Store) ListClientTasks(ctx context.Context, cardID int64, page model.Page, status string) (*model.PageResult[model.Task], error) {
	where := "WHERE card_id=$1"
	args := []any{cardID}
	n := 1
	if status != "" {
		n++
		where += fmt.Sprintf(" AND status=$%d", n)
		args = append(args, status)
	}
	var total int64
	err := s.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM tasks "+where, args...).Scan(&total)
	if err != nil {
		return nil, err
	}
	offset := page.Offset()
	q := fmt.Sprintf(
		`SELECT `+taskCols+` FROM tasks %s ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d`, where, n+1, n+2)
	args = append(args, page.Size, offset)
	rows, err := s.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.Task{}
	for rows.Next() {
		t, err := s.scanTaskRow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *t)
	}
	return &model.PageResult[model.Task]{Items: items, Total: total, Page: page.Page, Size: page.Size}, nil
}

// GetPendingTasks returns tasks waiting to be parsed, oldest first.
func (s *Store) GetPendingTasks(ctx context.Context, limit int) ([]model.Task, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT `+taskCols+` FROM tasks WHERE status='pending' ORDER BY created_at ASC, id ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Task
	for rows.Next() {
		t, err := s.scanTaskRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// SetParsed stores the parse result and queues the task. False if the task left pending meanwhile (e.g. cancelled).
func (s *Store) SetParsed(ctx context.Context, tx pgx.Tx, taskID int64, phone, content string, expireAt time.Time) (bool, error) {
	tag, err := tx.Exec(ctx,
		`UPDATE tasks SET target_phone=$1, content=$2, status='queued', expire_at=$3, updated_at=NOW()
		 WHERE id=$4 AND status='pending'`,
		phone, content, expireAt, taskID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// StalePending returns pending tasks that have been waiting longer than the parse deadline.
// Uses updated_at so retried tasks get a fresh parse window.
func (s *Store) StalePending(ctx context.Context, olderThan time.Time) ([]model.Task, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT `+taskCols+` FROM tasks WHERE status='pending' AND updated_at < $1 ORDER BY updated_at ASC, id ASC`, olderThan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Task
	for rows.Next() {
		t, err := s.scanTaskRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) GetQueuedTasks(ctx context.Context, limit int) ([]model.Task, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT `+taskCols+` FROM tasks WHERE status='queued' AND (expire_at IS NULL OR expire_at > NOW())
		 ORDER BY priority DESC, created_at ASC, id ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Task
	for rows.Next() {
		t, err := s.scanTaskRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, nil
}

func (s *Store) ExpireTasks(ctx context.Context) ([]model.Task, error) {
	rows, err := s.Pool.Query(ctx,
		`UPDATE tasks SET status='expired', finished_at=NOW(), updated_at=NOW()
		 WHERE status='queued' AND expire_at IS NOT NULL AND expire_at < NOW()
		 RETURNING id, card_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Task
	for rows.Next() {
		var t model.Task
		if err := rows.Scan(&t.ID, &t.CardID); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *Store) ExpireLeases(ctx context.Context) ([]model.Task, error) {
	rows, err := s.Pool.Query(ctx,
		`UPDATE tasks SET status='queued', sim_id=NULL, device_id=NULL, lease_until=NULL, updated_at=NOW()
		 WHERE status='assigned' AND lease_until IS NOT NULL AND lease_until < NOW()
		 RETURNING id, card_id, sim_id, device_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Task
	for rows.Next() {
		var t model.Task
		if err := rows.Scan(&t.ID, &t.CardID, &t.SimID, &t.DeviceID); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// ── Task Events ──

func (s *Store) InsertTaskEvent(ctx context.Context, tx pgx.Tx, e *model.TaskEvent) error {
	_, err := tx.Exec(ctx,
		`INSERT INTO task_events (task_id, from_status, to_status, actor_type, actor_id, sim_id, device_id, detail)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		e.TaskID, nilIfEmpty(e.FromStatus), e.ToStatus, nilIfEmpty(e.ActorType), e.ActorID, e.SimID, e.DeviceID, e.Detail,
	)
	return err
}

func (s *Store) GetTaskEvents(ctx context.Context, taskID int64) ([]model.TaskEvent, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT id,task_id,COALESCE(from_status,''),to_status,COALESCE(actor_type,''),actor_id,sim_id,device_id,detail,created_at
		 FROM task_events WHERE task_id=$1 ORDER BY created_at ASC, id ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.TaskEvent{}
	for rows.Next() {
		var e model.TaskEvent
		if err := rows.Scan(&e.ID, &e.TaskID, &e.FromStatus, &e.ToStatus,
			&e.ActorType, &e.ActorID, &e.SimID, &e.DeviceID, &e.Detail, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// ── Dashboard ──

func (s *Store) GetDashboardStats(ctx context.Context) (*model.DashboardStats, error) {
	st := &model.DashboardStats{}
	today := startOfToday()
	err := s.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM tasks WHERE created_at >= $1`, today).Scan(&st.TodayTasks)
	if err != nil {
		return nil, err
	}
	var succ, total int
	_ = s.Pool.QueryRow(ctx,
		`SELECT COALESCE(SUM(CASE WHEN status='success' THEN 1 ELSE 0 END),0),
		        COALESCE(SUM(CASE WHEN status IN ('success','failed') THEN 1 ELSE 0 END),0)
		 FROM tasks WHERE created_at >= $1`, today).Scan(&succ, &total)
	if total > 0 {
		st.SuccessRate = float64(succ) / float64(total) * 100
	}
	_ = s.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE status='online'`).Scan(&st.OnlineDevices)
	_ = s.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE deleted_at IS NULL`).Scan(&st.TotalDevices)
	st.WaitingDevices = s.CountWaitingEnrollments(ctx)
	_ = s.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM sims s JOIN devices d ON s.device_id=d.id
		 WHERE s.status='active' AND d.status='online'`).Scan(&st.AvailableSims)
	_ = s.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM sims s JOIN devices d ON s.device_id=d.id WHERE d.deleted_at IS NULL`).Scan(&st.TotalSims)
	_ = s.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM tasks WHERE status='queued'`).Scan(&st.QueuedTasks)
	return st, nil
}

func (s *Store) GetHourlyStats(ctx context.Context) ([]model.HourStat, error) {
	today := startOfToday()
	rows, err := s.Pool.Query(ctx,
		`SELECT EXTRACT(HOUR FROM created_at)::int AS h, COUNT(*)
		 FROM tasks WHERE created_at >= $1 GROUP BY h ORDER BY h`, today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.HourStat, 24)
	for i := range out {
		out[i].Hour = i
	}
	for rows.Next() {
		var h, c int
		if err := rows.Scan(&h, &c); err != nil {
			return nil, err
		}
		if h >= 0 && h < 24 {
			out[h].Count = c
		}
	}
	return out, nil
}

func (s *Store) GetFailReasons(ctx context.Context) ([]model.FailReason, error) {
	today := startOfToday()
	rows, err := s.Pool.Query(ctx,
		`SELECT COALESCE(NULLIF(fail_reason,''),'未知') AS reason, COUNT(*)
		 FROM tasks WHERE status='failed' AND created_at >= $1
		 GROUP BY reason ORDER BY COUNT(*) DESC LIMIT 10`, today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.FailReason{}
	for rows.Next() {
		var r model.FailReason
		if err := rows.Scan(&r.Reason, &r.Count); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// ── helpers ──

// Nullable text columns are coalesced so they scan into plain strings.
const taskCols = `id,task_no,card_id,source_url,COALESCE(target_phone,''),COALESCE(content,''),status,priority,
	sim_id,device_id,attempt,max_retry,expire_at,lease_until,finished_at,COALESCE(fail_reason,''),COALESCE(idempotency_key,''),created_at,updated_at,
	COALESCE((SELECT code FROM cards WHERE cards.id=tasks.card_id),''),
	COALESCE((SELECT name FROM devices WHERE devices.id=tasks.device_id),''),
	COALESCE((SELECT phone_number FROM sims WHERE sims.id=tasks.sim_id),'')`

func (s *Store) scanTask(row pgx.Row) (*model.Task, error) {
	t := &model.Task{}
	err := row.Scan(&t.ID, &t.TaskNo, &t.CardID, &t.SourceURL, &t.TargetPhone, &t.Content,
		&t.Status, &t.Priority, &t.SimID, &t.DeviceID, &t.Attempt, &t.MaxRetry,
		&t.ExpireAt, &t.LeaseUntil, &t.FinishedAt, &t.FailReason, &t.IdempotencyKey, &t.CreatedAt, &t.UpdatedAt,
		&t.CardCode, &t.DeviceName, &t.SimPhone)
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (s *Store) scanTaskRow(rows pgx.Rows) (*model.Task, error) {
	t := &model.Task{}
	err := rows.Scan(&t.ID, &t.TaskNo, &t.CardID, &t.SourceURL, &t.TargetPhone, &t.Content,
		&t.Status, &t.Priority, &t.SimID, &t.DeviceID, &t.Attempt, &t.MaxRetry,
		&t.ExpireAt, &t.LeaseUntil, &t.FinishedAt, &t.FailReason, &t.IdempotencyKey, &t.CreatedAt, &t.UpdatedAt,
		&t.CardCode, &t.DeviceName, &t.SimPhone)
	if err != nil {
		return nil, err
	}
	return t, nil
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// TriedSims returns, for each task, the SIMs it has already been dispatched to.
func (s *Store) TriedSims(ctx context.Context, taskIDs []int64) (map[int64]map[int64]bool, error) {
	out := map[int64]map[int64]bool{}
	if len(taskIDs) == 0 {
		return out, nil
	}
	rows, err := s.Pool.Query(ctx,
		`SELECT DISTINCT task_id, sim_id FROM task_events
		 WHERE task_id = ANY($1) AND to_status = 'assigned' AND sim_id IS NOT NULL`, taskIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t, sim int64
		if err := rows.Scan(&t, &sim); err != nil {
			return nil, err
		}
		if out[t] == nil {
			out[t] = map[int64]bool{}
		}
		out[t][sim] = true
	}
	return out, nil
}

// FailStaleSending fails tasks whose device confirmed them but never reported a
// result within the timeout (for example the phone went offline for good).
func (s *Store) FailStaleSending(ctx context.Context, timeout time.Duration) ([]model.Task, error) {
	rows, err := s.Pool.Query(ctx,
		`UPDATE tasks SET status='failed', finished_at=NOW(), fail_reason='设备未回报发送结果', updated_at=NOW()
		 WHERE status='sending' AND updated_at < $1
		 RETURNING id, card_id, sim_id, device_id`, time.Now().Add(-timeout))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Task
	for rows.Next() {
		var t model.Task
		if err := rows.Scan(&t.ID, &t.CardID, &t.SimID, &t.DeviceID); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListVerifyingTasks returns tasks waiting for Google YDtwf/wcuxue confirmation.
func (s *Store) ListVerifyingTasks(ctx context.Context) ([]model.Task, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT `+taskCols+` FROM tasks WHERE status='verifying' ORDER BY updated_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Task
	for rows.Next() {
		t, err := s.scanTaskRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}
