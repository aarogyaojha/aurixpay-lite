// Command seed idempotently populates development users and customer accounts in account_db.
package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"os"
	"time"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/auth"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/config"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/platform"
)

type seedUser struct {
	email    string
	fullName string
	role     string
	balance  string
	hasAcct  bool
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "seed fatal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadSeed()
	if err != nil {
		return fmt.Errorf("load seed config: %w", err)
	}

	logger := platform.NewLogger(os.Getenv("LOG_LEVEL"))

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := platform.NewPostgresPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect postgres: %w", err)
	}
	defer pool.Close()

	// Hash SEED_PASSWORD at runtime so no password hash is ever committed to source control.
	passwordHash, err := auth.HashPassword(cfg.SeedPassword)
	if err != nil {
		return fmt.Errorf("hash seed password: %w", err)
	}

	users := []seedUser{
		{email: "staff@aurix.test", fullName: "Aurix Staff", role: "staff", hasAcct: false},
		{email: "alice@aurix.test", fullName: "Alice Shrestha", role: "customer", balance: "50000.00", hasAcct: true},
		{email: "bob@aurix.test", fullName: "Bob Karki", role: "customer", balance: "15000.50", hasAcct: true},
		{email: "carol@aurix.test", fullName: "Carol Tamang", role: "customer", balance: "2500.00", hasAcct: true},
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const upsertUserQuery = `
		INSERT INTO users (email, full_name, password_hash, role)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (email) DO UPDATE
		SET full_name = EXCLUDED.full_name,
		    password_hash = EXCLUDED.password_hash,
		    role = EXCLUDED.role
		RETURNING id::text
	`
	const insertAccountQuery = `
		INSERT INTO accounts (user_id, account_number, balance, currency)
		VALUES ($1::uuid, $2, $3::numeric, 'NPR')
		ON CONFLICT (user_id) DO NOTHING
	`

	accountsCreated := 0
	for _, u := range users {
		var userID string
		if err := tx.QueryRow(ctx, upsertUserQuery, u.email, u.fullName, passwordHash, u.role).Scan(&userID); err != nil {
			return fmt.Errorf("upsert user %s: %w", u.email, err)
		}

		if u.hasAcct {
			acctNum, err := generateAccountNumber()
			if err != nil {
				return fmt.Errorf("generate account number for %s: %w", u.email, err)
			}
			tag, err := tx.Exec(ctx, insertAccountQuery, userID, acctNum, u.balance)
			if err != nil {
				return fmt.Errorf("insert account for %s: %w", u.email, err)
			}
			if tag.RowsAffected() == 1 {
				accountsCreated++
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit seed tx: %w", err)
	}

	logger.Info("seed completed",
		"users_upserted", len(users),
		"accounts_created", accountsCreated,
	)
	return nil
}

func generateAccountNumber() (string, error) {
	maxVal := big.NewInt(10000000000)
	n, err := rand.Int(rand.Reader, maxVal)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("AURIX%010d", n.Int64()), nil
}
