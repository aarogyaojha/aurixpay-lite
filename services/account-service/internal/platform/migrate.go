package platform

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/migrations"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

// RunMigrations applies all pending embedded up-migrations against databaseURL
// using the pgx v5 driver and logs the resulting schema version.
// It is safe to run on every startup because ErrNoChange is treated as a no-op.
func RunMigrations(databaseURL string, logger *slog.Logger) (uint, error) {
	pgx5URL, err := toPGX5Scheme(databaseURL)
	if err != nil {
		return 0, err
	}

	sourceDriver, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return 0, fmt.Errorf("create embedded migration source: %w", err)
	}

	m, err := migrate.NewWithSourceInstance("iofs", sourceDriver, pgx5URL)
	if err != nil {
		return 0, fmt.Errorf("initialize migrator: %w", err)
	}
	defer func() {
		srcErr, dbErr := m.Close()
		if srcErr != nil || dbErr != nil {
			logger.Warn("failed to close migration handles", "source_err", srcErr, "db_err", dbErr)
		}
	}()

	changed := true
	if err := m.Up(); err != nil {
		if errors.Is(err, migrate.ErrNoChange) {
			changed = false
		} else {
			return 0, fmt.Errorf("apply migrations: %w", err)
		}
	}

	version, dirty, err := m.Version()
	if err != nil && !errors.Is(err, migrate.ErrNilVersion) {
		return 0, fmt.Errorf("read migration version: %w", err)
	}

	logger.Info("database migrations checked",
		"version", version,
		"dirty", dirty,
		"changed", changed,
	)

	return version, nil
}

// toPGX5Scheme rewrites postgres/postgresql URLs to pgx5 so golang-migrate
// routes connections through the pgx/v5 driver instead of lib/pq.
func toPGX5Scheme(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse database url: %w", err)
	}
	switch u.Scheme {
	case "postgres", "postgresql", "pgx5":
		u.Scheme = "pgx5"
	default:
		return "", fmt.Errorf("unsupported database url scheme %q", u.Scheme)
	}
	return u.String(), nil
}
