package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"qr-task2/internal/model"
)

// A pending request counts as waiting while the phone keeps polling; one that
// stopped (app closed, phone off) drops out of the list until it polls again.
const EnrollActiveWindow = 10 * time.Minute

var ErrEnrollmentGone = errors.New("enrollment not pending")

const enrollCols = `id, device_key, pair_code, model, app_version, ip, status, device_id, last_seen_at, created_at`

func scanEnrollment(row pgx.Row) (*model.Enrollment, error) {
	e := &model.Enrollment{}
	err := row.Scan(&e.ID, &e.DeviceKey, &e.PairCode, &e.Model, &e.AppVersion, &e.IP, &e.Status,
		&e.DeviceID, &e.LastSeenAt, &e.CreatedAt)
	return e, err
}

// GetEnrollmentByKey returns pgx.ErrNoRows when this phone has never applied.
func (s *Store) GetEnrollmentByKey(ctx context.Context, key string) (*model.Enrollment, error) {
	return scanEnrollment(s.Pool.QueryRow(ctx,
		`SELECT `+enrollCols+` FROM device_enrollments WHERE device_key=$1`, key))
}

func (s *Store) CreateEnrollment(ctx context.Context, e *model.Enrollment) error {
	return s.Pool.QueryRow(ctx,
		`INSERT INTO device_enrollments (device_key, pair_code, model, app_version, ip)
		 VALUES ($1,$2,$3,$4,$5) RETURNING id, status, last_seen_at, created_at`,
		e.DeviceKey, e.PairCode, e.Model, e.AppVersion, e.IP,
	).Scan(&e.ID, &e.Status, &e.LastSeenAt, &e.CreatedAt)
}

// TouchEnrollment records that the phone is still waiting, with its latest details.
func (s *Store) TouchEnrollment(ctx context.Context, id int64, model, appVersion, ip string) error {
	_, err := s.Pool.Exec(ctx,
		`UPDATE device_enrollments SET last_seen_at=NOW(), updated_at=NOW(),
		   model=COALESCE(NULLIF($2,''), model), app_version=COALESCE(NULLIF($3,''), app_version), ip=$4
		 WHERE id=$1`, id, model, appVersion, ip)
	return err
}

// PairCodeInUse reports whether a waiting phone already shows this code.
func (s *Store) PairCodeInUse(ctx context.Context, code string) bool {
	var used bool
	_ = s.Pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM device_enrollments WHERE pair_code=$1 AND status='pending' AND last_seen_at > $2)`,
		code, time.Now().Add(-EnrollActiveWindow)).Scan(&used)
	return used
}

func (s *Store) CountWaitingEnrollments(ctx context.Context) int {
	var n int
	_ = s.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM device_enrollments WHERE status='pending' AND last_seen_at > $1`,
		time.Now().Add(-EnrollActiveWindow)).Scan(&n)
	return n
}

func (s *Store) ListWaitingEnrollments(ctx context.Context) ([]model.Enrollment, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT `+enrollCols+` FROM device_enrollments
		 WHERE status='pending' AND last_seen_at > $1 ORDER BY created_at, id`,
		time.Now().Add(-EnrollActiveWindow))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Enrollment{}
	for rows.Next() {
		e, err := scanEnrollment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, nil
}

// ApproveEnrollment creates the device for a waiting phone. The phone collects
// its token on its next poll.
func (s *Store) ApproveEnrollment(ctx context.Context, id int64, name string) (*model.Enrollment, int64, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback(ctx)
	e, err := scanEnrollment(tx.QueryRow(ctx,
		`SELECT `+enrollCols+` FROM device_enrollments WHERE id=$1 AND status='pending' FOR UPDATE`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, ErrEnrollmentGone
	}
	if err != nil {
		return nil, 0, err
	}
	var deviceID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO devices (name, status, app_version, ip, meta) VALUES ($1, 'offline', $2, $3, $4) RETURNING id`,
		name, e.AppVersion, e.IP, rawJSON(map[string]any{"model": e.Model}),
	).Scan(&deviceID); err != nil {
		return nil, 0, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE device_enrollments SET status='approved', device_id=$2, updated_at=NOW() WHERE id=$1`,
		id, deviceID); err != nil {
		return nil, 0, err
	}
	if err := s.InsertDeviceEventTx(ctx, tx, deviceID, nil, "registered",
		map[string]any{"model": e.Model, "app_version": e.AppVersion, "ip": e.IP, "pair_code": e.PairCode}); err != nil {
		return nil, 0, err
	}
	return e, deviceID, tx.Commit(ctx)
}

func (s *Store) RejectEnrollment(ctx context.Context, id int64) (*model.Enrollment, error) {
	e, err := scanEnrollment(s.Pool.QueryRow(ctx,
		`UPDATE device_enrollments SET status='rejected', updated_at=NOW()
		 WHERE id=$1 AND status='pending' RETURNING `+enrollCols, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrEnrollmentGone
	}
	return e, err
}

// CleanupEnrollments drops requests that stopped polling a day ago, and rejections.
func (s *Store) CleanupEnrollments(ctx context.Context) (int64, error) {
	tag, err := s.Pool.Exec(ctx,
		`DELETE FROM device_enrollments WHERE status IN ('pending','rejected') AND last_seen_at < NOW() - INTERVAL '1 day'`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
