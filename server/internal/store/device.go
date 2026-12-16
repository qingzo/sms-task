package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"qr-task2/internal/model"
)

// ── Device ──

func (s *Store) GetDeviceByID(ctx context.Context, id int64) (*model.Device, error) {
	d := &model.Device{}
	err := s.Pool.QueryRow(ctx,
		`SELECT id, name, COALESCE(reg_code,''), COALESCE(token_hash,''), status, last_heartbeat_at, COALESCE(app_version,''), COALESCE(ip,''), meta, created_at, updated_at
		 FROM devices WHERE id = $1`, id,
	).Scan(&d.ID, &d.Name, &d.RegCode, &d.TokenHash, &d.Status, &d.LastHeartbeatAt,
		&d.AppVersion, &d.IP, &d.Meta, &d.CreatedAt, &d.UpdatedAt)
	return d, err
}

var (
	ErrDeviceGone = errors.New("device not found")
	ErrDeviceBusy = errors.New("device has tasks being sent")
)

// DeleteDevice removes a phone from service. The row stays (marked deleted) so task
// history keeps its name; its token stops working, its SIMs stop receiving tasks,
// and its enrollment is dropped, so the same phone must apply again to come back.
// Refused while the phone is sending: that result would otherwise be lost.
func (s *Store) DeleteDevice(ctx context.Context, id int64) (string, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var busy bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM tasks WHERE device_id=$1 AND status='sending')`, id).Scan(&busy); err != nil {
		return "", err
	}
	if busy {
		return "", ErrDeviceBusy
	}
	var name string
	err = tx.QueryRow(ctx,
		`UPDATE devices SET deleted_at=NOW(), token_hash=NULL, status='offline', updated_at=NOW()
		 WHERE id=$1 AND deleted_at IS NULL RETURNING COALESCE(name,'')`, id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrDeviceGone
	}
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE sims SET status='disabled', updated_at=NOW() WHERE device_id=$1`, id); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM device_enrollments WHERE device_id=$1`, id); err != nil {
		return "", err
	}
	if err := s.InsertDeviceEventTx(ctx, tx, id, nil, "deleted", nil); err != nil {
		return "", err
	}
	return name, tx.Commit(ctx)
}

// SetDeviceToken stores the fingerprint of the device's current token; older tokens stop working.
func (s *Store) SetDeviceToken(ctx context.Context, id int64, tokenHash string) error {
	_, err := s.Pool.Exec(ctx,
		`UPDATE devices SET token_hash=$1, updated_at=NOW() WHERE id=$2`, tokenHash, id)
	return err
}

func (s *Store) ListDevices(ctx context.Context) ([]model.Device, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT id, name, COALESCE(reg_code,''), COALESCE(token_hash,''), status, last_heartbeat_at, COALESCE(app_version,''), COALESCE(ip,''), meta, created_at, updated_at
		 FROM devices WHERE deleted_at IS NULL ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Device{}
	for rows.Next() {
		d := model.Device{}
		if err := rows.Scan(&d.ID, &d.Name, &d.RegCode, &d.TokenHash, &d.Status, &d.LastHeartbeatAt,
			&d.AppVersion, &d.IP, &d.Meta, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *Store) UpdateHeartbeat(ctx context.Context, deviceID int64, ip string) error {
	now := time.Now()
	_, err := s.Pool.Exec(ctx,
		`UPDATE devices SET status='online', last_heartbeat_at=$1, ip=$2, updated_at=$1 WHERE id=$3 AND deleted_at IS NULL`,
		now, ip, deviceID)
	return err
}

func (s *Store) SetDeviceOffline(ctx context.Context, deviceID int64) error {
	_, err := s.Pool.Exec(ctx,
		`UPDATE devices SET status='offline', updated_at=NOW() WHERE id=$1`, deviceID)
	return err
}

func (s *Store) GetStaleDevices(ctx context.Context, timeout time.Duration) ([]model.Device, error) {
	cutoff := time.Now().Add(-timeout)
	rows, err := s.Pool.Query(ctx,
		`SELECT id, name FROM devices WHERE status='online' AND (last_heartbeat_at IS NULL OR last_heartbeat_at < $1)`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Device{}
	for rows.Next() {
		d := model.Device{}
		if err := rows.Scan(&d.ID, &d.Name); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// ReturnDeviceTasks puts a device's dispatched-but-unconfirmed tasks back in the queue.
// Tasks already in "sending" stay put: the phone may have sent the SMS and will
// report the result when it reconnects, so re-queueing them could send twice.
func (s *Store) ReturnDeviceTasks(ctx context.Context, deviceID int64) (int, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx,
		`UPDATE tasks SET status='queued', sim_id=NULL, device_id=NULL, lease_until=NULL, updated_at=NOW()
		 WHERE device_id=$1 AND status='assigned' RETURNING id`, deviceID)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := s.InsertTaskEvent(ctx, tx, &model.TaskEvent{TaskID: id, FromStatus: model.TaskAssigned,
			ToStatus: model.TaskQueued, ActorType: "system", DeviceID: &deviceID,
			Detail: rawJSON(map[string]any{"reason": "device_offline"})}); err != nil {
			return 0, err
		}
	}
	return len(ids), tx.Commit(ctx)
}

// ── SIM ──

// A SIM's own limit columns are NULL unless an admin set them for that card;
// NULL means "follow the default in settings", so changing the default reaches
// every card that has not been set individually.
const (
	simDailyLimit = `COALESCE(s.daily_limit, (SELECT (value #>> '{}')::int FROM settings WHERE key = 'sim_daily_limit'), 100)`
	simTotalLimit = `COALESCE(s.total_limit, (SELECT (value #>> '{}')::int FROM settings WHERE key = 'sim_total_limit'), 0)`
	simCols       = `s.id, s.device_id, s.slot, s.phone_number, COALESCE(s.iccid,''), COALESCE(s.carrier,''), s.status, ` +
		simTotalLimit + `, s.total_sent, ` + simDailyLimit + `, s.sent_today, s.fail_streak,
		s.last_sent_at, s.cool_until, s.created_at, s.updated_at, s.daily_limit IS NOT NULL, s.total_limit IS NOT NULL, s.no_service`
)

// UpsertSim records a SIM reported by a phone; a card is identified by its slot.
// Many SIMs do not expose their own number, so the phone and ICCID may be empty;
// an empty value never overwrites a known one (an admin may have typed the number in).
// A different ICCID or number in the slot means the card was swapped: counters start
// over and the limits go back to following the defaults.
// Returns true when a swap was detected.
func (s *Store) UpsertSim(ctx context.Context, sim *model.Sim) (swapped bool, err error) {
	var oldPhone, oldICCID string
	err = s.Pool.QueryRow(ctx,
		`SELECT phone_number, COALESCE(iccid,'') FROM sims WHERE device_id=$1 AND slot=$2`,
		sim.DeviceID, sim.Slot).Scan(&oldPhone, &oldICCID)
	switch {
	case err == nil:
		swapped = (sim.ICCID != "" && oldICCID != "" && sim.ICCID != oldICCID) ||
			(sim.PhoneNumber != "" && oldPhone != "" && sim.PhoneNumber != oldPhone)
	case errors.Is(err, pgx.ErrNoRows):
	default:
		return false, err
	}
	_, err = s.Pool.Exec(ctx,
		`INSERT INTO sims (device_id, slot, phone_number, iccid, carrier, no_service)
		 VALUES ($1,$2,$3,$4,$5,$7)
		 ON CONFLICT (device_id, slot) DO UPDATE SET
			no_service   = EXCLUDED.no_service,
			phone_number = CASE WHEN $6 THEN EXCLUDED.phone_number ELSE COALESCE(NULLIF(EXCLUDED.phone_number,''), sims.phone_number) END,
			iccid        = CASE WHEN $6 THEN EXCLUDED.iccid ELSE COALESCE(EXCLUDED.iccid, sims.iccid) END,
			carrier      = CASE WHEN $6 THEN EXCLUDED.carrier ELSE COALESCE(EXCLUDED.carrier, sims.carrier) END,
			total_sent   = CASE WHEN $6 THEN 0 ELSE sims.total_sent END,
			sent_today   = CASE WHEN $6 THEN 0 ELSE sims.sent_today END,
			fail_streak  = CASE WHEN $6 THEN 0 ELSE sims.fail_streak END,
			last_sent_at = CASE WHEN $6 THEN NULL ELSE sims.last_sent_at END,
			daily_limit  = CASE WHEN $6 THEN NULL ELSE sims.daily_limit END,
			total_limit  = CASE WHEN $6 THEN NULL ELSE sims.total_limit END,
			status       = CASE WHEN $6 AND sims.status = 'fused' THEN 'active' ELSE sims.status END,
			cool_until   = CASE WHEN $6 THEN NULL ELSE sims.cool_until END,
			updated_at   = NOW()`,
		sim.DeviceID, sim.Slot, sim.PhoneNumber, nilIfEmpty(sim.ICCID), nilIfEmpty(sim.Carrier), swapped, sim.NoService)
	return swapped, err
}

// SetSimPhone records a card's number by hand (empty clears it) and, when given, its carrier.
func (s *Store) SetSimPhone(ctx context.Context, simID int64, phone, carrier string) error {
	_, err := s.Pool.Exec(ctx,
		`UPDATE sims SET phone_number=$1, carrier=COALESCE(NULLIF($2,''), carrier), updated_at=NOW() WHERE id=$3`,
		phone, carrier, simID)
	return err
}

func (s *Store) ListSimsByDevice(ctx context.Context, deviceID int64) ([]model.Sim, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT `+simCols+` FROM sims s WHERE s.device_id=$1 ORDER BY s.slot`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSims(rows)
}

func (s *Store) GetAvailableSims(ctx context.Context, sendInterval time.Duration) ([]model.Sim, error) {
	now := time.Now()
	coolBefore := now.Add(-sendInterval)
	rows, err := s.Pool.Query(ctx,
		`SELECT `+simCols+`
		 FROM sims s JOIN devices d ON s.device_id = d.id
		 WHERE d.status = 'online'
		   AND s.status = 'active'
		   AND NOT s.no_service
		   AND (s.cool_until IS NULL OR s.cool_until < $1)
		   AND (s.last_sent_at IS NULL OR s.last_sent_at < $2)
		   AND s.sent_today < `+simDailyLimit+`
		   AND (`+simTotalLimit+` = 0 OR s.total_sent < `+simTotalLimit+`)
		   AND NOT EXISTS (
		       SELECT 1 FROM tasks t WHERE t.sim_id = s.id AND t.status IN ('assigned','sending')
		   )
		 ORDER BY s.total_sent ASC`, now, coolBefore)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSims(rows)
}

// RecordSimUsage counts one send attempt against the SIM's daily and total usage.
// A failure extends the fail streak; reaching the threshold pauses the SIM.
// Returns true when this attempt tripped the fuse.
func (s *Store) RecordSimUsage(ctx context.Context, tx pgx.Tx, simID int64, success bool, fuseThreshold int, fuseDuration time.Duration) (bool, error) {
	var fused bool
	err := tx.QueryRow(ctx,
		`UPDATE sims SET
			sent_today = sent_today + 1, total_sent = total_sent + 1, last_sent_at = NOW(),
			fail_streak = CASE WHEN $2 THEN 0 ELSE fail_streak + 1 END,
			status     = CASE WHEN NOT $2 AND $3 > 0 AND fail_streak + 1 >= $3 AND status = 'active' THEN 'fused' ELSE status END,
			cool_until = CASE WHEN NOT $2 AND $3 > 0 AND fail_streak + 1 >= $3 AND status = 'active' THEN $4 ELSE cool_until END,
			updated_at = NOW()
		 WHERE id = $1
		 RETURNING (NOT $2 AND $3 > 0 AND fail_streak = $3 AND status = 'fused')`,
		simID, success, fuseThreshold, time.Now().Add(fuseDuration),
	).Scan(&fused)
	return fused, err
}

// RecoverFusedSims re-enables SIMs whose fuse pause has ended.
func (s *Store) RecoverFusedSims(ctx context.Context) (int64, error) {
	tag, err := s.Pool.Exec(ctx,
		`UPDATE sims SET status='active', fail_streak=0, cool_until=NULL, updated_at=NOW()
		 WHERE status='fused' AND cool_until IS NOT NULL AND cool_until < NOW()`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (s *Store) ToggleSim(ctx context.Context, simID int64) (string, error) {
	var newStatus string
	err := s.Pool.QueryRow(ctx,
		`UPDATE sims SET
			status = CASE WHEN status='active' THEN 'disabled' ELSE 'active' END,
			fail_streak = CASE WHEN status!='active' THEN 0 ELSE fail_streak END,
			cool_until = NULL,
			updated_at = NOW()
		 WHERE id=$1 RETURNING status`, simID,
	).Scan(&newStatus)
	return newStatus, err
}

func (s *Store) UnfuseSim(ctx context.Context, simID int64) error {
	_, err := s.Pool.Exec(ctx,
		`UPDATE sims SET status='active', fail_streak=0, cool_until=NULL, updated_at=NOW() WHERE id=$1`, simID)
	return err
}

// SetSimLimits sets one card's limits; nil means follow the default.
func (s *Store) SetSimLimits(ctx context.Context, simID int64, dailyLimit, totalLimit *int) error {
	_, err := s.Pool.Exec(ctx,
		`UPDATE sims SET daily_limit=$1, total_limit=$2, updated_at=NOW() WHERE id=$3`,
		dailyLimit, totalLimit, simID)
	return err
}

func (s *Store) ResetDailySent(ctx context.Context) (int64, error) {
	tag, err := s.Pool.Exec(ctx, `UPDATE sims SET sent_today=0, updated_at=NOW() WHERE sent_today > 0`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// ── Device Events ──

func (s *Store) InsertDeviceEvent(ctx context.Context, deviceID int64, simID *int64, eventType string, detail map[string]any) error {
	_, err := s.Pool.Exec(ctx,
		`INSERT INTO device_events (device_id, sim_id, type, detail) VALUES ($1,$2,$3,$4)`,
		deviceID, simID, eventType, rawJSON(detail))
	return err
}

func (s *Store) InsertDeviceEventTx(ctx context.Context, tx pgx.Tx, deviceID int64, simID *int64, eventType string, detail map[string]any) error {
	_, err := tx.Exec(ctx,
		`INSERT INTO device_events (device_id, sim_id, type, detail) VALUES ($1,$2,$3,$4)`,
		deviceID, simID, eventType, rawJSON(detail))
	return err
}

func rawJSON(v map[string]any) *json.RawMessage {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	r := json.RawMessage(b)
	return &r
}

func scanSims(rows pgx.Rows) ([]model.Sim, error) {
	out := []model.Sim{}
	for rows.Next() {
		s := model.Sim{}
		if err := rows.Scan(&s.ID, &s.DeviceID, &s.Slot, &s.PhoneNumber, &s.ICCID, &s.Carrier,
			&s.Status, &s.TotalLimit, &s.TotalSent, &s.DailyLimit, &s.SentToday,
			&s.FailStreak, &s.LastSentAt, &s.CoolUntil, &s.CreatedAt, &s.UpdatedAt,
			&s.DailyCustom, &s.TotalCustom, &s.NoService); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// UpdateDeviceInfo stores the app version and latest status reported in a heartbeat.
func (s *Store) UpdateDeviceInfo(ctx context.Context, deviceID int64, appVersion string, meta map[string]any) error {
	_, err := s.Pool.Exec(ctx,
		`UPDATE devices SET app_version = COALESCE(NULLIF($1,''), app_version),
		   meta = COALESCE(meta, '{}'::jsonb) || COALESCE($2::jsonb, '{}'::jsonb), updated_at = NOW()
		 WHERE id = $3`, appVersion, rawJSON(meta), deviceID)
	return err
}

func (s *Store) MarkAllDevicesOffline(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `UPDATE devices SET status='offline', updated_at=NOW() WHERE status<>'offline'`)
	return err
}

// DeviceEventRow is a device event with display names joined in.
type DeviceEventRow struct {
	model.DeviceEvent
	DeviceName string `json:"device_name"`
	SimPhone   string `json:"sim_phone"`
}

func (s *Store) ListDeviceEvents(ctx context.Context, page model.Page) (*model.PageResult[DeviceEventRow], error) {
	var total int64
	if err := s.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM device_events`).Scan(&total); err != nil {
		return nil, err
	}
	offset := page.Offset()
	rows, err := s.Pool.Query(ctx,
		`SELECT e.id, e.device_id, e.sim_id, e.type, e.detail, e.created_at,
		        COALESCE(d.name,''), COALESCE(sm.phone_number,'')
		 FROM device_events e
		 LEFT JOIN devices d ON d.id = e.device_id
		 LEFT JOIN sims sm ON sm.id = e.sim_id
		 ORDER BY e.created_at DESC, e.id DESC LIMIT $1 OFFSET $2`, page.Size, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []DeviceEventRow{}
	for rows.Next() {
		var r DeviceEventRow
		if err := rows.Scan(&r.ID, &r.DeviceID, &r.SimID, &r.Type, &r.Detail, &r.CreatedAt, &r.DeviceName, &r.SimPhone); err != nil {
			return nil, err
		}
		items = append(items, r)
	}
	return &model.PageResult[DeviceEventRow]{Items: items, Total: total, Page: page.Page, Size: page.Size}, nil
}

// SimPhone returns a SIM's number for log entries; empty if it no longer exists.
func (s *Store) SimPhone(ctx context.Context, simID int64) string {
	var p string
	_ = s.Pool.QueryRow(ctx, `SELECT phone_number FROM sims WHERE id=$1`, simID).Scan(&p)
	return p
}

// RawJSON encodes a detail map for a JSONB column; nil stays NULL.
func RawJSON(v map[string]any) *json.RawMessage { return rawJSON(v) }
