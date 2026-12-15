package store

import (
	"context"
	"encoding/json"
	"strconv"

	"qr-task2/internal/model"
)

func (s *Store) GetSettings(ctx context.Context) ([]model.Setting, error) {
	rows, err := s.Pool.Query(ctx, `SELECT key, value, updated_by, updated_at FROM settings ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Setting
	for rows.Next() {
		var st model.Setting
		if err := rows.Scan(&st.Key, &st.Value, &st.UpdatedBy, &st.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

func (s *Store) GetSettingInt(ctx context.Context, key string, fallback int) int {
	var raw json.RawMessage
	err := s.Pool.QueryRow(ctx, `SELECT value FROM settings WHERE key=$1`, key).Scan(&raw)
	if err != nil {
		return fallback
	}
	v, err := strconv.Atoi(string(raw))
	if err != nil {
		return fallback
	}
	return v
}

func (s *Store) PutSettings(ctx context.Context, settings map[string]int, adminID int64) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for k, v := range settings {
		val, _ := json.Marshal(v)
		_, err := tx.Exec(ctx,
			`INSERT INTO settings (key, value, updated_by, updated_at) VALUES ($1, $2, $3, NOW())
			 ON CONFLICT (key) DO UPDATE SET value=$2, updated_by=$3, updated_at=NOW()`,
			k, val, adminID)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) PutSettingJSON(ctx context.Context, key string, val any, adminID int64) error {
	raw, err := json.Marshal(val)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx,
		`INSERT INTO settings (key, value, updated_by, updated_at) VALUES ($1, $2, $3, NOW())
		 ON CONFLICT (key) DO UPDATE SET value=$2, updated_by=$3, updated_at=NOW()`,
		key, raw, adminID)
	return err
}
