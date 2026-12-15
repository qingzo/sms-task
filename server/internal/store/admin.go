package store

import (
	"context"
	"qr-task2/internal/model"
	"time"
)

func (s *Store) GetAdminByUsername(ctx context.Context, username string) (*model.Admin, error) {
	a := &model.Admin{}
	err := s.Pool.QueryRow(ctx,
		`SELECT id, username, password_hash, role, status, last_login_at, created_at, updated_at
		 FROM admins WHERE username = $1`, username,
	).Scan(&a.ID, &a.Username, &a.PasswordHash, &a.Role, &a.Status, &a.LastLoginAt, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (s *Store) GetAdminByID(ctx context.Context, id int64) (*model.Admin, error) {
	a := &model.Admin{}
	err := s.Pool.QueryRow(ctx,
		`SELECT id, username, password_hash, role, status, last_login_at, created_at, updated_at
		 FROM admins WHERE id = $1`, id,
	).Scan(&a.ID, &a.Username, &a.PasswordHash, &a.Role, &a.Status, &a.LastLoginAt, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (s *Store) UpdateAdminLogin(ctx context.Context, id int64) error {
	_, err := s.Pool.Exec(ctx,
		`UPDATE admins SET last_login_at = $1, updated_at = $1 WHERE id = $2`,
		time.Now(), id,
	)
	return err
}

func (s *Store) UpdateAdminPassword(ctx context.Context, id int64, hash string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE admins SET password_hash=$1, updated_at=NOW() WHERE id=$2`, hash, id)
	return err
}
