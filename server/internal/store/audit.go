package store

import (
	"context"
	"encoding/json"
	"fmt"

	"qr-task2/internal/model"
)

func (s *Store) InsertAudit(ctx context.Context, adminID int64, action, targetType string, targetID *int64, before, after any, ip string) error {
	var bj, aj *json.RawMessage
	if before != nil {
		b, _ := json.Marshal(before)
		raw := json.RawMessage(b)
		bj = &raw
	}
	if after != nil {
		a, _ := json.Marshal(after)
		raw := json.RawMessage(a)
		aj = &raw
	}
	_, err := s.Pool.Exec(ctx,
		`INSERT INTO audit_logs (admin_id, action, target_type, target_id, before_data, after_data, ip)
		 VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		adminID, action, targetType, targetID, bj, aj, ip)
	return err
}

func (s *Store) ListAuditLogs(ctx context.Context, page model.Page, action string) (*model.PageResult[model.AuditLog], error) {
	where := "WHERE 1=1"
	args := []any{}
	n := 0
	if action != "" {
		n++
		where += fmt.Sprintf(" AND action=$%d", n)
		args = append(args, action)
	}
	var total int64
	err := s.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM audit_logs "+where, args...).Scan(&total)
	if err != nil {
		return nil, err
	}
	offset := page.Offset()
	q := fmt.Sprintf(
		`SELECT id, admin_id, action, COALESCE(target_type,''), target_id, before_data, after_data, COALESCE(ip,''), created_at
		 FROM audit_logs %s ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d`, where, n+1, n+2)
	args = append(args, page.Size, offset)
	rows, err := s.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.AuditLog{}
	for rows.Next() {
		l := model.AuditLog{}
		if err := rows.Scan(&l.ID, &l.AdminID, &l.Action, &l.TargetType, &l.TargetID,
			&l.BeforeData, &l.AfterData, &l.IP, &l.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, l)
	}
	return &model.PageResult[model.AuditLog]{Items: items, Total: total, Page: page.Page, Size: page.Size}, nil
}
