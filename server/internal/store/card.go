package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"qr-task2/internal/model"
)

// ErrNoBalance means the card is inactive, expired, or has no credit left.
var ErrNoBalance = errors.New("card has no available balance")

// ── Card CRUD ──

func (s *Store) CreateCards(ctx context.Context, cards []model.Card) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, c := range cards {
		_, err := tx.Exec(ctx,
			`INSERT INTO cards (code, total, status, expires_at, batch_no, remark) VALUES ($1,$2,$3,$4,$5,$6)`,
			c.Code, c.Total, c.Status, c.ExpiresAt, c.BatchNo, c.Remark,
		)
		if err != nil {
			return fmt.Errorf("insert card %s: %w", c.Code, err)
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) GetCardByCode(ctx context.Context, code string) (*model.Card, error) {
	c := &model.Card{}
	err := s.Pool.QueryRow(ctx,
		`SELECT id,code,total,used,frozen,status,expires_at,COALESCE(batch_no,''),COALESCE(remark,''),created_at,updated_at
		 FROM cards WHERE code=$1`, code,
	).Scan(&c.ID, &c.Code, &c.Total, &c.Used, &c.Frozen, &c.Status,
		&c.ExpiresAt, &c.BatchNo, &c.Remark, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (s *Store) GetCardByID(ctx context.Context, id int64) (*model.Card, error) {
	c := &model.Card{}
	err := s.Pool.QueryRow(ctx,
		`SELECT id,code,total,used,frozen,status,expires_at,COALESCE(batch_no,''),COALESCE(remark,''),created_at,updated_at
		 FROM cards WHERE id=$1`, id,
	).Scan(&c.ID, &c.Code, &c.Total, &c.Used, &c.Frozen, &c.Status,
		&c.ExpiresAt, &c.BatchNo, &c.Remark, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (s *Store) ListCards(ctx context.Context, page model.Page, status, search string) (*model.PageResult[model.Card], error) {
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
		where += fmt.Sprintf(" AND (code ILIKE $%d OR batch_no ILIKE $%d OR remark ILIKE $%d)", n, n, n)
		args = append(args, "%"+search+"%")
	}

	var total int64
	err := s.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM cards "+where, args...).Scan(&total)
	if err != nil {
		return nil, err
	}

	offset := page.Offset()
	query := fmt.Sprintf("SELECT id,code,total,used,frozen,status,expires_at,COALESCE(batch_no,''),COALESCE(remark,''),created_at,updated_at FROM cards %s ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d", where, n+1, n+2)
	args = append(args, page.Size, offset)

	rows, err := s.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []model.Card{}
	for rows.Next() {
		c := model.Card{}
		if err := rows.Scan(&c.ID, &c.Code, &c.Total, &c.Used, &c.Frozen, &c.Status,
			&c.ExpiresAt, &c.BatchNo, &c.Remark, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, c)
	}
	return &model.PageResult[model.Card]{Items: items, Total: total, Page: page.Page, Size: page.Size}, nil
}

func (s *Store) ToggleCard(ctx context.Context, id int64) (string, error) {
	var newStatus string
	err := s.Pool.QueryRow(ctx,
		`UPDATE cards SET
			status = CASE WHEN status='active' THEN 'disabled' ELSE 'active' END,
			updated_at = NOW()
		 WHERE id=$1 RETURNING status`, id,
	).Scan(&newStatus)
	return newStatus, err
}

// ── Freeze / Settle / Release (in tx) ──

func (s *Store) FreezeOne(ctx context.Context, tx pgx.Tx, cardID int64, taskID int64) error {
	tag, err := tx.Exec(ctx,
		`UPDATE cards SET frozen = frozen + 1, updated_at = NOW()
		 WHERE id = $1 AND status = 'active' AND (total - used - frozen) >= 1
		   AND (expires_at IS NULL OR expires_at > NOW())`, cardID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoBalance
	}
	return s.insertLedger(ctx, tx, cardID, "freeze", -1, &taskID, "client", nil)
}

func (s *Store) SettleOne(ctx context.Context, tx pgx.Tx, cardID int64, taskID int64) error {
	_, err := tx.Exec(ctx,
		`UPDATE cards SET frozen = frozen - 1, used = used + 1, updated_at = NOW() WHERE id = $1 AND frozen > 0`, cardID)
	if err != nil {
		return err
	}
	return s.insertLedger(ctx, tx, cardID, "settle", -1, &taskID, "system", nil)
}

func (s *Store) ReleaseOne(ctx context.Context, tx pgx.Tx, cardID int64, taskID int64) error {
	_, err := tx.Exec(ctx,
		`UPDATE cards SET frozen = frozen - 1, updated_at = NOW() WHERE id = $1 AND frozen > 0`, cardID)
	if err != nil {
		return err
	}
	return s.insertLedger(ctx, tx, cardID, "release", 1, &taskID, "system", nil)
}

func (s *Store) Recharge(ctx context.Context, cardID int64, amount int, adminID int64, remark string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `UPDATE cards SET total = total + $1, updated_at = NOW() WHERE id = $2`, amount, cardID)
	if err != nil {
		return err
	}
	if err := s.insertLedgerWithRemark(ctx, tx, cardID, "recharge", amount, nil, "admin", &adminID, remark); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) AdjustCard(ctx context.Context, cardID int64, delta int, adminID int64, remark string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx,
		`UPDATE cards SET total = total + $1, updated_at = NOW()
		 WHERE id = $2 AND total + $1 >= used + frozen`, delta, cardID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoBalance
	}
	if err := s.insertLedgerWithRemark(ctx, tx, cardID, "adjust", delta, nil, "admin", &adminID, remark); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) insertLedger(ctx context.Context, tx pgx.Tx, cardID int64, typ string, delta int, taskID *int64, opType string, opID *int64) error {
	return s.insertLedgerWithRemark(ctx, tx, cardID, typ, delta, taskID, opType, opID, "")
}

func (s *Store) insertLedgerWithRemark(ctx context.Context, tx pgx.Tx, cardID int64, typ string, delta int, taskID *int64, opType string, opID *int64, remark string) error {
	// Get current available balance after the update
	var bal int
	err := tx.QueryRow(ctx, `SELECT total - used - frozen FROM cards WHERE id = $1`, cardID).Scan(&bal)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO card_ledger (card_id, type, delta, balance_after, task_id, operator_type, operator_id, remark)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		cardID, typ, delta, bal, taskID, opType, opID, remark,
	)
	return err
}

// ── Ledger Query ──

func (s *Store) ListCardLedger(ctx context.Context, cardID int64, page model.Page) (*model.PageResult[model.CardLedger], error) {
	var total int64
	err := s.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM card_ledger WHERE card_id=$1`, cardID).Scan(&total)
	if err != nil {
		return nil, err
	}
	offset := page.Offset()
	rows, err := s.Pool.Query(ctx,
		`SELECT id,card_id,type,delta,balance_after,task_id,COALESCE(operator_type,''),operator_id,COALESCE(remark,''),created_at
		 FROM card_ledger WHERE card_id=$1 ORDER BY created_at DESC, id DESC LIMIT $2 OFFSET $3`,
		cardID, page.Size, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.CardLedger{}
	for rows.Next() {
		l := model.CardLedger{}
		if err := rows.Scan(&l.ID, &l.CardID, &l.Type, &l.Delta, &l.BalanceAfter,
			&l.TaskID, &l.OperatorType, &l.OperatorID, &l.Remark, &l.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, l)
	}
	return &model.PageResult[model.CardLedger]{Items: items, Total: total, Page: page.Page, Size: page.Size}, nil
}

// ── Begin Tx (exposed for service layer) ──

func (s *Store) BeginTx(ctx context.Context) (pgx.Tx, error) {
	return s.Pool.Begin(ctx)
}

// ── Card expiry check ──

func (s *Store) ExpireCards(ctx context.Context) (int64, error) {
	tag, err := s.Pool.Exec(ctx,
		`UPDATE cards SET status='expired', updated_at=NOW()
		 WHERE status='active' AND expires_at IS NOT NULL AND expires_at < $1`, time.Now())
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
