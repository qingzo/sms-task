package store

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"qr-task2/internal/config"
)

// BusinessTZ is the time zone for "today", daily SIM limits and hourly charts.
const BusinessTZ = "Asia/Shanghai"

var businessLoc = func() *time.Location {
	loc, err := time.LoadLocation(BusinessTZ)
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}()

func startOfToday() time.Time {
	now := time.Now().In(businessLoc)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, businessLoc)
}

// TodayKey returns the business date as YYYYMMDD.
func TodayKey() int {
	y, m, d := time.Now().In(businessLoc).Date()
	return y*10000 + int(m)*100 + d
}

type Store struct {
	Pool          *pgxpool.Pool
	migrationPath string
}

func New(ctx context.Context, cfg config.DBConfig) (*Store, error) {
	dsn := fmt.Sprintf(
		"postgres://%s:%s@%s:%d/%s?sslmode=disable",
		cfg.User, cfg.Password, cfg.Host, cfg.Port, cfg.Name,
	)
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}
	poolCfg.MaxConns = int32(cfg.MaxConns)
	// Day boundaries and hourly stats are computed in business time on both sides.
	poolCfg.ConnConfig.RuntimeParams["timezone"] = BusinessTZ
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	return &Store{Pool: pool, migrationPath: "migrations"}, nil
}

func (s *Store) Close() {
	s.Pool.Close()
}

func (s *Store) Migrate(ctx context.Context) error {
	// Create migration tracking table
	_, err := s.Pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS _migrations (
			id SERIAL PRIMARY KEY,
			name VARCHAR(255) NOT NULL UNIQUE,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("create migration table: %w", err)
	}

	// Find migration dir: try relative paths
	dir := s.migrationPath
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		// Try from executable directory
		exe, _ := os.Executable()
		dir = filepath.Join(filepath.Dir(exe), "migrations")
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		slog.Warn("no migrations directory found, skipping")
		return nil
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read migrations dir: %w", err)
	}

	// Sort entries by name
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		// Check if already applied
		var exists bool
		err := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM _migrations WHERE name=$1)`, name).Scan(&exists)
		if err != nil {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if exists {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		tx, err := s.Pool.Begin(ctx)
		if err != nil {
			return fmt.Errorf("begin tx for %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, string(data)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("exec migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO _migrations (name) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
		slog.Info("applied migration", "name", name)
	}
	return nil
}
