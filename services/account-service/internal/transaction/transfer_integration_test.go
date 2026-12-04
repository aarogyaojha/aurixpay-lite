//go:build integration

package transaction

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/platform"
)

func TestTransferConcurrency_Integration(t *testing.T) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Fatal("DATABASE_URL must be set to run integration tests")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := platform.NewPostgresPool(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	email := "conc-" + suffix + "@aurix.test"
	acctNum := "CONC" + suffix[len(suffix)-10:]

	var userID, accountID, beneficiaryID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (email, full_name, password_hash, role) VALUES ($1, 'Concurrency User', 'not-a-login-hash', 'customer') RETURNING id::text`,
		email,
	).Scan(&userID); err != nil {
		pool.Close()
		t.Fatalf("insert test user: %v", err)
	}

	t.Cleanup(func() {
		defer pool.Close()
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		if accountID != "" {
			if _, err := pool.Exec(cleanCtx, `DELETE FROM outbox_events WHERE payload->>'fromAccountId' = $1`, accountID); err != nil {
				t.Errorf("cleanup outbox_events: %v", err)
			}
			if _, err := pool.Exec(cleanCtx, `DELETE FROM transactions WHERE from_account_id = $1::uuid`, accountID); err != nil {
				t.Errorf("cleanup transactions: %v", err)
			}
		}
		if _, err := pool.Exec(cleanCtx, `DELETE FROM beneficiaries WHERE user_id = $1::uuid`, userID); err != nil {
			t.Errorf("cleanup beneficiaries: %v", err)
		}
		if _, err := pool.Exec(cleanCtx, `DELETE FROM accounts WHERE user_id = $1::uuid`, userID); err != nil {
			t.Errorf("cleanup accounts: %v", err)
		}
		if _, err := pool.Exec(cleanCtx, `DELETE FROM users WHERE id = $1::uuid`, userID); err != nil {
			t.Errorf("cleanup users: %v", err)
		}
	})

	if err := pool.QueryRow(ctx,
		`INSERT INTO accounts (user_id, account_number, balance, currency) VALUES ($1::uuid, $2, 1000.00, 'NPR') RETURNING id::text`,
		userID, acctNum,
	).Scan(&accountID); err != nil {
		t.Fatalf("insert test account: %v", err)
	}

	if err := pool.QueryRow(ctx,
		`INSERT INTO beneficiaries (user_id, name, account_number, bank_name) VALUES ($1::uuid, 'Target Recipient', '9876543210', 'Test Bank') RETURNING id::text`,
		userID,
	).Scan(&beneficiaryID); err != nil {
		t.Fatalf("insert test beneficiary: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(NewPgxTxRunner(pool), NewPgxHistoryRepository(pool), nil, logger)

	const totalRequests = 20
	start := make(chan struct{})
	errs := make(chan error, totalRequests)

	var wg sync.WaitGroup
	wg.Add(totalRequests)
	for i := 0; i < totalRequests; i++ {
		go func() {
			defer wg.Done()
			<-start
			_, err := svc.Transfer(ctx, userID, TransferInput{
				BeneficiaryID: beneficiaryID,
				AmountPaisa:   10000, // 100.00 NPR
			})
			errs <- err
		}()
	}

	close(start)
	wg.Wait()
	close(errs)

	successCount := 0
	insufficientCount := 0
	for err := range errs {
		if err == nil {
			successCount++
			continue
		}
		if errors.Is(err, ErrInsufficientFunds) {
			insufficientCount++
			continue
		}
		t.Fatalf("unexpected transfer error: %v", err)
	}

	if successCount != 10 {
		t.Fatalf("expected 10 succeeded transfers, got %d", successCount)
	}
	if insufficientCount != 10 {
		t.Fatalf("expected 10 insufficient-funds failures, got %d", insufficientCount)
	}

	var finalBalance string
	if err := pool.QueryRow(ctx, `SELECT balance::text FROM accounts WHERE id = $1::uuid`, accountID).Scan(&finalBalance); err != nil {
		t.Fatalf("query final balance: %v", err)
	}
	if finalBalance != "0.00" {
		t.Fatalf("expected final balance 0.00, got %s", finalBalance)
	}

	var txCount int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM transactions WHERE from_account_id = $1::uuid`, accountID).Scan(&txCount); err != nil {
		t.Fatalf("count transactions: %v", err)
	}
	if txCount != 10 {
		t.Fatalf("expected 10 transactions, got %d", txCount)
	}

	var outboxCount int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM outbox_events WHERE payload->>'fromAccountId' = $1`, accountID).Scan(&outboxCount); err != nil {
		t.Fatalf("count outbox events: %v", err)
	}
	if outboxCount != 10 {
		t.Fatalf("expected 10 outbox events, got %d", outboxCount)
	}
}

func TestHistoryAfterBeneficiaryDeletion_Integration(t *testing.T) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Fatal("DATABASE_URL must be set to run integration tests")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := platform.NewPostgresPool(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	email := "histdel-" + suffix + "@aurix.test"
	acctNum := "HDEL" + suffix[len(suffix)-10:]

	var userID, accountID, beneficiaryID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (email, full_name, password_hash, role) VALUES ($1, 'History Delete User', 'not-a-login-hash', 'customer') RETURNING id::text`,
		email,
	).Scan(&userID); err != nil {
		pool.Close()
		t.Fatalf("insert test user: %v", err)
	}

	t.Cleanup(func() {
		defer pool.Close()
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		if accountID != "" {
			if _, err := pool.Exec(cleanCtx, `DELETE FROM outbox_events WHERE payload->>'fromAccountId' = $1`, accountID); err != nil {
				t.Errorf("cleanup outbox_events: %v", err)
			}
			if _, err := pool.Exec(cleanCtx, `DELETE FROM transactions WHERE from_account_id = $1::uuid`, accountID); err != nil {
				t.Errorf("cleanup transactions: %v", err)
			}
		}
		if _, err := pool.Exec(cleanCtx, `DELETE FROM beneficiaries WHERE user_id = $1::uuid`, userID); err != nil {
			t.Errorf("cleanup beneficiaries: %v", err)
		}
		if _, err := pool.Exec(cleanCtx, `DELETE FROM accounts WHERE user_id = $1::uuid`, userID); err != nil {
			t.Errorf("cleanup accounts: %v", err)
		}
		if _, err := pool.Exec(cleanCtx, `DELETE FROM users WHERE id = $1::uuid`, userID); err != nil {
			t.Errorf("cleanup users: %v", err)
		}
	})

	if err := pool.QueryRow(ctx,
		`INSERT INTO accounts (user_id, account_number, balance, currency) VALUES ($1::uuid, $2, 1000.00, 'NPR') RETURNING id::text`,
		userID, acctNum,
	).Scan(&accountID); err != nil {
		t.Fatalf("insert test account: %v", err)
	}

	const benName = "Deleted Recipient"
	const benAcct = "112233445566"
	if err := pool.QueryRow(ctx,
		`INSERT INTO beneficiaries (user_id, name, account_number, bank_name) VALUES ($1::uuid, $2, $3, 'Nabil Bank') RETURNING id::text`,
		userID, benName, benAcct,
	).Scan(&beneficiaryID); err != nil {
		t.Fatalf("insert test beneficiary: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	historyRepo := NewPgxHistoryRepository(pool)
	svc := NewService(NewPgxTxRunner(pool), historyRepo, nil, logger)

	if _, err := svc.Transfer(ctx, userID, TransferInput{
		BeneficiaryID: beneficiaryID,
		AmountPaisa:   25050,
	}); err != nil {
		t.Fatalf("transfer failed: %v", err)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM beneficiaries WHERE id = $1::uuid AND user_id = $2::uuid`, beneficiaryID, userID); err != nil {
		t.Fatalf("delete beneficiary failed: %v", err)
	}

	page, err := historyRepo.ListByUser(ctx, userID, 1, 10)
	if err != nil {
		t.Fatalf("ListByUser failed: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("expected 1 item after beneficiary deletion, got total=%d len=%d", page.Total, len(page.Items))
	}

	item := page.Items[0]
	if item.BeneficiaryID != nil {
		t.Fatalf("expected nil BeneficiaryID after deletion, got %q", *item.BeneficiaryID)
	}
	if item.BeneficiaryName != benName || item.BeneficiaryAccountNumber != benAcct {
		t.Fatalf("expected copied beneficiary fields (%q, %q), got (%q, %q)", benName, benAcct, item.BeneficiaryName, item.BeneficiaryAccountNumber)
	}
}
