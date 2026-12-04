package transaction

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/auth"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/httpx"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/money"
	"github.com/go-chi/chi/v5"
)

type recordedOutbox struct {
	eventType string
	payload   []byte
}

type fakeTxState struct {
	accounts       map[string]AccountSnapshot     // userID -> AccountSnapshot
	beneficiaries  map[string]BeneficiarySnapshot // beneficiaryID -> snapshot
	benOwner       map[string]string              // beneficiaryID -> userID
	usedRefs       map[string]bool
	failNextInsert int
	transactions   []Transaction
	outbox         []recordedOutbox
	lockOrder      []string
	committed      bool
	afterCommit    func()
}

type fakeTxRunner struct {
	state *fakeTxState
}

func (r *fakeTxRunner) WithinTx(ctx context.Context, fn func(tx TxRepository) error) error {
	// Snapshot state so rollbacks leave state untouched just like a real DB transaction.
	acctsCopy := make(map[string]AccountSnapshot, len(r.state.accounts))
	for k, v := range r.state.accounts {
		acctsCopy[k] = v
	}
	txCopy := append([]Transaction(nil), r.state.transactions...)
	outboxCopy := append([]recordedOutbox(nil), r.state.outbox...)
	refsCopy := make(map[string]bool, len(r.state.usedRefs))
	for k, v := range r.state.usedRefs {
		refsCopy[k] = v
	}

	repo := &fakeTxRepo{
		state: &fakeTxState{
			accounts:       acctsCopy,
			beneficiaries:  r.state.beneficiaries,
			benOwner:       r.state.benOwner,
			usedRefs:       refsCopy,
			failNextInsert: r.state.failNextInsert,
			transactions:   txCopy,
			outbox:         outboxCopy,
		},
	}

	if err := fn(repo); err != nil {
		r.state.lockOrder = repo.state.lockOrder
		r.state.committed = false
		return err
	}

	r.state.accounts = repo.state.accounts
	r.state.transactions = repo.state.transactions
	r.state.outbox = repo.state.outbox
	r.state.usedRefs = repo.state.usedRefs
	r.state.failNextInsert = repo.state.failNextInsert
	r.state.lockOrder = repo.state.lockOrder
	r.state.committed = true
	if r.state.afterCommit != nil {
		r.state.afterCommit()
	}
	return nil
}

type fakeTxRepo struct {
	state *fakeTxState
}

func (r *fakeTxRepo) GetAccountForUpdate(_ context.Context, userID string) (*AccountSnapshot, error) {
	r.state.lockOrder = append(r.state.lockOrder, "account")
	acct, ok := r.state.accounts[userID]
	if !ok {
		return nil, ErrAccountNotFound
	}
	copyAcct := acct
	return &copyAcct, nil
}

func (r *fakeTxRepo) GetBeneficiary(_ context.Context, userID, beneficiaryID string) (*BeneficiarySnapshot, error) {
	r.state.lockOrder = append(r.state.lockOrder, "beneficiary")
	if r.state.benOwner[beneficiaryID] != userID {
		return nil, ErrBeneficiaryNotFound
	}
	ben, ok := r.state.beneficiaries[beneficiaryID]
	if !ok {
		return nil, ErrBeneficiaryNotFound
	}
	copyBen := ben
	return &copyBen, nil
}

func (r *fakeTxRepo) DebitAccount(_ context.Context, accountID string, amountPaisa int64) error {
	for uid, acct := range r.state.accounts {
		if acct.ID == accountID {
			acct.BalancePaisa -= amountPaisa
			r.state.accounts[uid] = acct
			return nil
		}
	}
	return ErrAccountNotFound
}

func (r *fakeTxRepo) InsertTransaction(_ context.Context, params InsertTransactionParams) (*Transaction, error) {
	if r.state.failNextInsert > 0 {
		r.state.failNextInsert--
		return nil, ErrDuplicateReference
	}
	if r.state.usedRefs[params.Reference] {
		return nil, ErrDuplicateReference
	}
	r.state.usedRefs[params.Reference] = true

	benID := params.BeneficiaryID
	tx := Transaction{
		ID:                       "tx-1",
		Reference:                params.Reference,
		FromAccountID:            params.FromAccountID,
		BeneficiaryID:            &benID,
		BeneficiaryName:          params.BeneficiaryName,
		BeneficiaryAccountNumber: params.BeneficiaryAccountNumber,
		Amount:                   money.FormatPaisa(params.AmountPaisa),
		Note:                     params.Note,
		Status:                   params.Status,
		CreatedAt:                time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC),
	}
	r.state.transactions = append(r.state.transactions, tx)
	return &tx, nil
}

func (r *fakeTxRepo) InsertOutboxEvent(_ context.Context, eventType string, payload []byte) error {
	r.state.outbox = append(r.state.outbox, recordedOutbox{eventType: eventType, payload: payload})
	return nil
}

type fakeInvalidator struct {
	state      *fakeTxState
	deleteCall int
	sawCommit  bool
	delCtxErr  error
	hadDeadl   bool
	err        error
}

func (c *fakeInvalidator) Delete(ctx context.Context, _ string) error {
	c.deleteCall++
	c.sawCommit = c.state.committed
	c.delCtxErr = ctx.Err()
	_, c.hadDeadl = ctx.Deadline()
	return c.err
}

type fakeHistoryRepo struct {
	page *HistoryPage
	err  error
}

func (f *fakeHistoryRepo) ListByUser(_ context.Context, _ string, page, pageSize int) (*HistoryPage, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.page != nil {
		res := *f.page
		res.Page = page
		res.PageSize = pageSize
		return &res, nil
	}
	return &HistoryPage{
		Items:    []Transaction{},
		Page:     page,
		PageSize: pageSize,
		Total:    0,
	}, nil
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestState() *fakeTxState {
	return &fakeTxState{
		accounts: map[string]AccountSnapshot{
			"user-1": {ID: "acct-1", BalancePaisa: 500000, Currency: "NPR"},
		},
		beneficiaries: map[string]BeneficiarySnapshot{
			"11111111-1111-1111-1111-111111111111": {
				ID:            "11111111-1111-1111-1111-111111111111",
				Name:          "Ram Thapa",
				AccountNumber: "1234567890",
			},
			"22222222-2222-2222-2222-222222222222": {
				ID:            "22222222-2222-2222-2222-222222222222",
				Name:          "Other User Friend",
				AccountNumber: "9999999999",
			},
		},
		benOwner: map[string]string{
			"11111111-1111-1111-1111-111111111111": "user-1",
			"22222222-2222-2222-2222-222222222222": "user-2",
		},
		usedRefs: map[string]bool{},
	}
}

func TestService_Transfer(t *testing.T) {
	ctx := context.Background()

	t.Run("success writes debit, transaction, outbox, and invalidates cache after commit", func(t *testing.T) {
		state := newTestState()
		cache := &fakeInvalidator{state: state}
		svc := NewService(&fakeTxRunner{state: state}, &fakeHistoryRepo{}, cache, discardLogger())

		note := "Rent"
		tx, err := svc.Transfer(ctx, "user-1", TransferInput{
			BeneficiaryID: "11111111-1111-1111-1111-111111111111",
			AmountPaisa:   125050,
			Note:          &note,
		})
		if err != nil {
			t.Fatalf("Transfer failed: %v", err)
		}
		if tx.Amount != "1250.50" || tx.Status != StatusCompleted {
			t.Fatalf("unexpected transaction: %+v", tx)
		}
		if !strings.HasPrefix(tx.Reference, "AX") || len(tx.Reference) != 18 {
			t.Fatalf("unexpected reference format %q", tx.Reference)
		}
		if state.accounts["user-1"].BalancePaisa != 500000-125050 {
			t.Fatalf("expected debited balance 374950, got %d", state.accounts["user-1"].BalancePaisa)
		}
		if len(state.transactions) != 1 || len(state.outbox) != 1 {
			t.Fatalf("expected 1 transaction and 1 outbox row, got tx=%d outbox=%d", len(state.transactions), len(state.outbox))
		}
		if state.outbox[0].eventType != OutboxEventTransferCompleted {
			t.Fatalf("unexpected eventType %q", state.outbox[0].eventType)
		}

		var payload TransferCompletedPayload
		if err := json.Unmarshal(state.outbox[0].payload, &payload); err != nil {
			t.Fatalf("unmarshal outbox payload: %v", err)
		}
		if payload.Version != 1 || payload.Amount != "1250.50" || payload.Currency != "NPR" || payload.Reference != tx.Reference {
			t.Fatalf("unexpected outbox payload: %+v", payload)
		}

		if cache.deleteCall != 1 || !cache.sawCommit {
			t.Fatalf("expected cache.Delete once after commit, calls=%d sawCommit=%v", cache.deleteCall, cache.sawCommit)
		}
		if len(state.lockOrder) != 2 || state.lockOrder[0] != "beneficiary" || state.lockOrder[1] != "account" {
			t.Fatalf("expected lock order [beneficiary account], got %v", state.lockOrder)
		}
	})

	t.Run("retries reference unique violation up to 3 times", func(t *testing.T) {
		state := newTestState()
		state.failNextInsert = 2
		svc := NewService(&fakeTxRunner{state: state}, &fakeHistoryRepo{}, &fakeInvalidator{state: state}, discardLogger())

		_, err := svc.Transfer(ctx, "user-1", TransferInput{
			BeneficiaryID: "11111111-1111-1111-1111-111111111111",
			AmountPaisa:   10000,
		})
		if err != nil {
			t.Fatalf("expected retry to succeed, got %v", err)
		}
	})

	t.Run("insufficient funds rolls back and does not invalidate cache", func(t *testing.T) {
		state := newTestState()
		cache := &fakeInvalidator{state: state}
		svc := NewService(&fakeTxRunner{state: state}, &fakeHistoryRepo{}, cache, discardLogger())

		_, err := svc.Transfer(ctx, "user-1", TransferInput{
			BeneficiaryID: "11111111-1111-1111-1111-111111111111",
			AmountPaisa:   600000,
		})
		if !errors.Is(err, ErrInsufficientFunds) {
			t.Fatalf("expected ErrInsufficientFunds, got %v", err)
		}
		if len(state.transactions) != 0 || len(state.outbox) != 0 || cache.deleteCall != 0 {
			t.Fatalf("expected no writes or cache invalidation on failure")
		}
	})

	t.Run("zero and negative amounts rejected before transaction", func(t *testing.T) {
		state := newTestState()
		cache := &fakeInvalidator{state: state}
		svc := NewService(&fakeTxRunner{state: state}, &fakeHistoryRepo{}, cache, discardLogger())

		for _, amt := range []int64{0, -500} {
			_, err := svc.Transfer(ctx, "user-1", TransferInput{
				BeneficiaryID: "11111111-1111-1111-1111-111111111111",
				AmountPaisa:   amt,
			})
			if !errors.Is(err, money.ErrAmountNotPositive) {
				t.Fatalf("amount %d: expected ErrAmountNotPositive, got %v", amt, err)
			}
		}
		if cache.deleteCall != 0 {
			t.Fatalf("cache must not be invalidated on validation error")
		}
	})

	t.Run("unknown and another user's beneficiary return ErrBeneficiaryNotFound without cache DEL", func(t *testing.T) {
		for _, benID := range []string{"99999999-9999-9999-9999-999999999999", "22222222-2222-2222-2222-222222222222"} {
			state := newTestState()
			cache := &fakeInvalidator{state: state}
			svc := NewService(&fakeTxRunner{state: state}, &fakeHistoryRepo{}, cache, discardLogger())

			_, err := svc.Transfer(ctx, "user-1", TransferInput{
				BeneficiaryID: benID,
				AmountPaisa:   10000,
			})
			if !errors.Is(err, ErrBeneficiaryNotFound) {
				t.Fatalf("beneficiary %s: expected ErrBeneficiaryNotFound, got %v", benID, err)
			}
			if cache.deleteCall != 0 || state.accounts["user-1"].BalancePaisa != 500000 {
				t.Fatalf("expected no balance change or cache invalidation")
			}
		}
	})

	t.Run("cache invalidation failure does not fail committed transfer", func(t *testing.T) {
		state := newTestState()
		cache := &fakeInvalidator{state: state, err: errors.New("redis down")}
		svc := NewService(&fakeTxRunner{state: state}, &fakeHistoryRepo{}, cache, discardLogger())

		tx, err := svc.Transfer(ctx, "user-1", TransferInput{
			BeneficiaryID: "11111111-1111-1111-1111-111111111111",
			AmountPaisa:   10000,
		})
		if err != nil {
			t.Fatalf("expected transfer to succeed despite cache error, got %v", err)
		}
		if tx == nil || !state.committed {
			t.Fatalf("expected committed transaction")
		}
	})

	t.Run("cache delete still runs with non-cancelled ctx if client disconnects after commit", func(t *testing.T) {
		reqCtx, cancelReq := context.WithCancel(context.Background())
		state := newTestState()
		state.afterCommit = cancelReq
		cache := &fakeInvalidator{state: state}
		svc := NewService(&fakeTxRunner{state: state}, &fakeHistoryRepo{}, cache, discardLogger())

		_, err := svc.Transfer(reqCtx, "user-1", TransferInput{
			BeneficiaryID: "11111111-1111-1111-1111-111111111111",
			AmountPaisa:   10000,
		})
		if err != nil {
			t.Fatalf("expected transfer to succeed, got %v", err)
		}
		if cache.deleteCall != 1 || cache.delCtxErr != nil || !cache.hadDeadl {
			t.Fatalf("expected cache.Delete with active deadline context, calls=%d err=%v deadline=%v", cache.deleteCall, cache.delCtxErr, cache.hadDeadl)
		}
	})

	t.Run("unknown beneficiary with low balance returns ErrBeneficiaryNotFound", func(t *testing.T) {
		state := newTestState()
		state.accounts["user-1"] = AccountSnapshot{ID: "acct-1", BalancePaisa: 100, Currency: "NPR"}
		cache := &fakeInvalidator{state: state}
		svc := NewService(&fakeTxRunner{state: state}, &fakeHistoryRepo{}, cache, discardLogger())

		_, err := svc.Transfer(ctx, "user-1", TransferInput{
			BeneficiaryID: "99999999-9999-9999-9999-999999999999",
			AmountPaisa:   500000,
		})
		if !errors.Is(err, ErrBeneficiaryNotFound) {
			t.Fatalf("expected ErrBeneficiaryNotFound even when balance is low, got %v", err)
		}
		if len(state.lockOrder) != 1 || state.lockOrder[0] != "beneficiary" {
			t.Fatalf("expected only beneficiary lookup without locking account, got %v", state.lockOrder)
		}
		if cache.deleteCall != 0 {
			t.Fatalf("expected no cache invalidation")
		}
	})
}

func TestHandler_CreateTransfer(t *testing.T) {
	logger := discardLogger()
	tokens, _ := auth.NewTokenManager("0123456789abcdef0123456789abcdef", time.Hour)
	customerToken, _, _ := tokens.Issue("user-1", "customer")
	staffToken, _, _ := tokens.Issue("staff-1", "staff")

	setupRouter := func() http.Handler {
		state := newTestState()
		historyRepo := &fakeHistoryRepo{
			page: &HistoryPage{
				Items: []Transaction{{
					ID:                       "tx-1",
					Reference:                "AX20261203ABCDEFGH",
					FromAccountID:            "acct-1",
					BeneficiaryName:          "Ram Thapa",
					BeneficiaryAccountNumber: "1234567890",
					Amount:                   "100.00",
					Status:                   StatusCompleted,
					CreatedAt:                time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC),
				}},
				Total: 1,
			},
		}
		svc := NewService(&fakeTxRunner{state: state}, historyRepo, &fakeInvalidator{state: state}, logger)
		h := NewHandler(svc, logger)
		return httpx.NewRouter(logger, nil, func(r chi.Router) {
			r.Group(func(cr chi.Router) {
				cr.Use(httpx.Authenticate(tokens, logger))
				cr.Use(httpx.RequireRole("customer", logger))
				cr.Post("/transfers", h.CreateTransfer)
				cr.Get("/transactions", h.ListHistory)
			})
		})
	}

	t.Run("happy path returns 201", func(t *testing.T) {
		router := setupRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/transfers", strings.NewReader(`{"beneficiaryId":"11111111-1111-1111-1111-111111111111","amount":"100.50","note":"Coffee"}`))
		req.Header.Set("Authorization", "Bearer "+customerToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d (%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("insufficient funds returns 422 INSUFFICIENT_FUNDS", func(t *testing.T) {
		router := setupRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/transfers", strings.NewReader(`{"beneficiaryId":"11111111-1111-1111-1111-111111111111","amount":"99999.00"}`))
		req.Header.Set("Authorization", "Bearer "+customerToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422, got %d (%s)", rec.Code, rec.Body.String())
		}
		var env httpx.ErrorEnvelope
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
		if env.Error.Code != httpx.CodeInsufficientFunds {
			t.Fatalf("expected code %q, got %q", httpx.CodeInsufficientFunds, env.Error.Code)
		}
	})

	t.Run("invalid amount returns 400", func(t *testing.T) {
		router := setupRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/transfers", strings.NewReader(`{"beneficiaryId":"11111111-1111-1111-1111-111111111111","amount":"-5"}`))
		req.Header.Set("Authorization", "Bearer "+customerToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d (%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("staff token gets 403", func(t *testing.T) {
		router := setupRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/transfers", strings.NewReader(`{"beneficiaryId":"11111111-1111-1111-1111-111111111111","amount":"10.00"}`))
		req.Header.Set("Authorization", "Bearer "+staffToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
	})

	t.Run("history happy path 200 and invalid pagination 400", func(t *testing.T) {
		router := setupRouter()

		req := httptest.NewRequest(http.MethodGet, "/api/v1/transactions?page=2&pageSize=5", nil)
		req.Header.Set("Authorization", "Bearer "+customerToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
		}
		var page HistoryPage
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatalf("unmarshal history page: %v", err)
		}
		if page.Page != 2 || page.PageSize != 5 || page.Total != 1 || len(page.Items) != 1 {
			t.Fatalf("unexpected history page: %+v", page)
		}

		for _, badQuery := range []string{"?page=0", "?page=abc", "?pageSize=0", "?pageSize=51", "?pageSize=bad"} {
			badReq := httptest.NewRequest(http.MethodGet, "/api/v1/transactions"+badQuery, nil)
			badReq.Header.Set("Authorization", "Bearer "+customerToken)
			badRec := httptest.NewRecorder()
			router.ServeHTTP(badRec, badReq)
			if badRec.Code != http.StatusBadRequest {
				t.Fatalf("query %s: expected 400, got %d (%s)", badQuery, badRec.Code, badRec.Body.String())
			}
		}
	})
}
