// Command seed idempotently populates development users, customer accounts,
// sample beneficiaries, and demo transaction history for Alice in account_db.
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

type seedBeneficiary struct {
	userEmail     string
	name          string
	accountNumber string
	bankName      string
}

type seedTransaction struct {
	reference     string
	benAcctNumber string
	amount        string
	note          string
	status        string
	daysAgo       int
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

	beneficiaries := []seedBeneficiary{
		{userEmail: "alice@aurix.test", name: "Sita Gurung", accountNumber: "100100200301", bankName: "Nabil Bank"},
		{userEmail: "alice@aurix.test", name: "Ramesh Adhikari", accountNumber: "100100200302", bankName: "Global IME Bank"},
		{userEmail: "bob@aurix.test", name: "Nisha Magar", accountNumber: "200200300401", bankName: "NIC Asia Bank"},
		{userEmail: "bob@aurix.test", name: "Kiran Bhattarai", accountNumber: "200200300402", bankName: "Siddhartha Bank"},
		{userEmail: "carol@aurix.test", name: "Prakash Lama", accountNumber: "300300400501", bankName: "Himalayan Bank"},
		{userEmail: "carol@aurix.test", name: "Anita Rai", accountNumber: "300300400502", bankName: "Sanima Bank"},
	}

	// Demo history for Alice so dashboard and paginated history have realistic rows on startup.
	// Note: these seeded transactions are demo history only and do not reconcile with Alice's opening balance.
	aliceHistory := []seedTransaction{
		{reference: "AXSEED2026120101", benAcctNumber: "100100200301", amount: "1200.00", note: "Monthly internet bill", status: "completed", daysAgo: 15},
		{reference: "AXSEED2026120102", benAcctNumber: "100100200302", amount: "450.50", note: "Lunch split", status: "completed", daysAgo: 13},
		{reference: "AXSEED2026120103", benAcctNumber: "100100200301", amount: "3500.00", note: "Grocery reimbursement", status: "flagged", daysAgo: 11},
		{reference: "AXSEED2026120104", benAcctNumber: "100100200302", amount: "825.00", note: "Bookstore order", status: "completed", daysAgo: 9},
		{reference: "AXSEED2026120105", benAcctNumber: "100100200301", amount: "2100.00", note: "Electricity share", status: "approved", daysAgo: 7},
		{reference: "AXSEED2026120106", benAcctNumber: "100100200302", amount: "650.25", note: "Coffee beans", status: "completed", daysAgo: 5},
		{reference: "AXSEED2026120107", benAcctNumber: "100100200301", amount: "4800.00", note: "Apartment maintenance", status: "flagged", daysAgo: 3},
		{reference: "AXSEED2026120108", benAcctNumber: "100100200302", amount: "990.00", note: "Ride share settle", status: "completed", daysAgo: 1},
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
	const selectAccountIDQuery = `
		SELECT id::text FROM accounts WHERE user_id = $1::uuid
	`
	const insertBeneficiaryQuery = `
		INSERT INTO beneficiaries (user_id, name, account_number, bank_name)
		VALUES ($1::uuid, $2, $3, $4)
		ON CONFLICT (user_id, account_number) DO NOTHING
	`
	const selectBeneficiaryQuery = `
		SELECT id::text, name, account_number
		FROM beneficiaries
		WHERE user_id = $1::uuid AND account_number = $2
	`
	const insertTxQuery = `
		INSERT INTO transactions (
			reference, from_account_id, beneficiary_id,
			beneficiary_name, beneficiary_account_number,
			amount, note, status, created_at
		)
		VALUES ($1, $2::uuid, $3::uuid, $4, $5, $6::numeric, $7, $8, $9)
		ON CONFLICT (reference) DO NOTHING
	`

	userIDs := make(map[string]string, len(users))
	accountIDs := make(map[string]string, len(users))
	accountsCreated := 0

	for _, u := range users {
		var userID string
		if err := tx.QueryRow(ctx, upsertUserQuery, u.email, u.fullName, passwordHash, u.role).Scan(&userID); err != nil {
			return fmt.Errorf("upsert user %s: %w", u.email, err)
		}
		userIDs[u.email] = userID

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

			var accountID string
			if err := tx.QueryRow(ctx, selectAccountIDQuery, userID).Scan(&accountID); err != nil {
				return fmt.Errorf("select account id for %s: %w", u.email, err)
			}
			accountIDs[u.email] = accountID
		}
	}

	beneficiariesCreated := 0
	for _, b := range beneficiaries {
		uid := userIDs[b.userEmail]
		tag, err := tx.Exec(ctx, insertBeneficiaryQuery, uid, b.name, b.accountNumber, b.bankName)
		if err != nil {
			return fmt.Errorf("insert beneficiary %s for %s: %w", b.accountNumber, b.userEmail, err)
		}
		if tag.RowsAffected() == 1 {
			beneficiariesCreated++
		}
	}

	aliceID := userIDs["alice@aurix.test"]
	aliceAcctID := accountIDs["alice@aurix.test"]
	baseNow := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	transactionsCreated := 0

	for _, h := range aliceHistory {
		var benID, benName, benAcct string
		if err := tx.QueryRow(ctx, selectBeneficiaryQuery, aliceID, h.benAcctNumber).Scan(&benID, &benName, &benAcct); err != nil {
			return fmt.Errorf("lookup alice beneficiary %s: %w", h.benAcctNumber, err)
		}
		createdAt := baseNow.Add(-time.Duration(h.daysAgo) * 24 * time.Hour)
		tag, err := tx.Exec(ctx, insertTxQuery, h.reference, aliceAcctID, benID, benName, benAcct, h.amount, h.note, h.status, createdAt)
		if err != nil {
			return fmt.Errorf("insert demo tx %s: %w", h.reference, err)
		}
		if tag.RowsAffected() == 1 {
			transactionsCreated++
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit seed tx: %w", err)
	}

	logger.Info("seed completed",
		"users_upserted", len(users),
		"accounts_created", accountsCreated,
		"beneficiaries_created", beneficiariesCreated,
		"transactions_created", transactionsCreated,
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
