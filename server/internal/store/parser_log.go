package store

import (
	"context"
	"fmt"
	"time"

	"qr-task2/internal/model"
)

func (s *Store) InsertParserLog(ctx context.Context, l *model.ParserLog) error {
	_, err := s.Pool.Exec(ctx,
		`INSERT INTO parser_logs (task_id, step, attempt, proxy, http_status, latency_ms, payload, error)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		l.TaskID, l.Step, l.Attempt, nilIfEmpty(l.Proxy), l.HTTPStatus, l.LatencyMs, nilIfEmpty(l.Payload), nilIfEmpty(l.Error),
	)
	return err
}

func (s *Store) ListTaskParserLogs(ctx context.Context, taskID int64) ([]model.ParserLog, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT l.id, l.task_id, COALESCE(t.task_no,''), l.step, l.attempt, COALESCE(l.proxy,''),
		        l.http_status, l.latency_ms, COALESCE(l.payload,''), COALESCE(l.error,''), l.created_at
		 FROM parser_logs l
		 LEFT JOIN tasks t ON t.id = l.task_id
		 WHERE l.task_id = $1
		 ORDER BY l.id ASC
		 LIMIT 500`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.ParserLog{}
	for rows.Next() {
		var l model.ParserLog
		if err := rows.Scan(&l.ID, &l.TaskID, &l.TaskNo, &l.Step, &l.Attempt, &l.Proxy,
			&l.HTTPStatus, &l.LatencyMs, &l.Payload, &l.Error, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) ListParserLogs(ctx context.Context, page model.Page, step, search string, onlyError bool) (*model.PageResult[model.ParserLog], error) {
	where := "WHERE 1=1"
	args := []any{}
	n := 0
	if step != "" {
		n++
		where += fmt.Sprintf(" AND l.step=$%d", n)
		args = append(args, step)
	}
	if onlyError {
		where += " AND (COALESCE(l.error,'') <> '' OR l.http_status >= 400)"
	}
	if search != "" {
		n++
		where += fmt.Sprintf(" AND (t.task_no ILIKE $%d OR COALESCE(l.proxy,'') ILIKE $%d OR COALESCE(l.payload,'') ILIKE $%d OR COALESCE(l.error,'') ILIKE $%d)", n, n, n, n)
		args = append(args, "%"+search+"%")
	}

	var total int64
	err := s.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM parser_logs l LEFT JOIN tasks t ON t.id = l.task_id `+where, args...).Scan(&total)
	if err != nil {
		return nil, err
	}

	offset := page.Offset()
	q := fmt.Sprintf(
		`SELECT l.id, l.task_id, COALESCE(t.task_no,''), l.step, l.attempt, COALESCE(l.proxy,''),
		        l.http_status, l.latency_ms, COALESCE(l.payload,''), COALESCE(l.error,''), l.created_at
		 FROM parser_logs l
		 LEFT JOIN tasks t ON t.id = l.task_id
		 %s ORDER BY l.created_at DESC, l.id DESC LIMIT $%d OFFSET $%d`, where, n+1, n+2)
	args = append(args, page.Size, offset)

	rows, err := s.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.ParserLog{}
	for rows.Next() {
		var l model.ParserLog
		if err := rows.Scan(&l.ID, &l.TaskID, &l.TaskNo, &l.Step, &l.Attempt, &l.Proxy,
			&l.HTTPStatus, &l.LatencyMs, &l.Payload, &l.Error, &l.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, l)
	}
	return &model.PageResult[model.ParserLog]{Items: items, Total: total, Page: page.Page, Size: page.Size}, rows.Err()
}

func (s *Store) PruneParserLogs(ctx context.Context, olderThan time.Time) (int64, error) {
	tag, err := s.Pool.Exec(ctx, `DELETE FROM parser_logs WHERE created_at < $1`, olderThan)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
