package transaction

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"time"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/money"
)

const (
	maxReferenceRetries   = 3
	refAlphabet           = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	cacheInvalidateTimeout = 2 * time.Second
)

// DashboardInvalidator deletes the cached dashboard entry after a transfer commits.
type DashboardInvalidator interface {
	Delete(ctx context.Context, userID string) error
}

// TransferInput holds validated transfer parameters passed to Service.Transfer.
type TransferInput struct {
	BeneficiaryID string
	AmountPaisa   int64
	Note          *string
}

// Service implements atomic fund transfer execution and history retrieval.
type Service struct {
	txRunner TxRunner
	history  HistoryRepository
	cache    DashboardInvalidator
	logger   *slog.Logger
	refGen   func(now time.Time) (string, error)
}

// NewService constructs a transaction Service with txRunner, historyRepo, and optional cache invalidator.
func NewService(txRunner TxRunner, historyRepo HistoryRepository, cache DashboardInvalidator, logger *slog.Logger) *Service {
	return &Service{
		txRunner: txRunner,
		history:  historyRepo,
		cache:    cache,
		logger:   logger,
		refGen:   generateReference,
	}
}

// ListHistory returns a paginated transaction slice for userID.
func (s *Service) ListHistory(ctx context.Context, userID string, page, pageSize int) (*HistoryPage, error) {
	return s.history.ListByUser(ctx, userID, page, pageSize)
}

// Transfer debits the caller's account, records a completed transaction, and writes an
// outbox event in a single atomic database transaction.
func (s *Service) Transfer(ctx context.Context, userID string, input TransferInput) (*Transaction, error) {
	if input.AmountPaisa <= 0 {
		return nil, money.ErrAmountNotPositive
	}
	if input.AmountPaisa > money.MaxTransferPaisa {
		return nil, money.ErrAmountTooLarge
	}

	var created *Transaction
	err := s.txRunner.WithinTx(ctx, func(tx TxRepository) error {
		// Lock order: beneficiaries (FOR SHARE) before accounts (FOR UPDATE).
		// Looking up the beneficiary first ensures an unknown beneficiary returns 404 even
		// when the sender's balance is low, and FOR SHARE blocks concurrent beneficiary
		// deletion until this transaction completes. Delete paths never touch accounts,
		// so this fixed lock order cannot deadlock.
		ben, err := tx.GetBeneficiary(ctx, userID, input.BeneficiaryID)
		if err != nil {
			return err
		}

		acct, err := tx.GetAccountForUpdate(ctx, userID)
		if err != nil {
			return err
		}

		if acct.BalancePaisa < input.AmountPaisa {
			return ErrInsufficientFunds
		}

		if err := tx.DebitAccount(ctx, acct.ID, input.AmountPaisa); err != nil {
			return err
		}

		var inserted *Transaction
		for attempt := 0; attempt < maxReferenceRetries; attempt++ {
			ref, err := s.refGen(time.Now().UTC())
			if err != nil {
				return fmt.Errorf("generate transfer reference: %w", err)
			}

			inserted, err = tx.InsertTransaction(ctx, InsertTransactionParams{
				Reference:                ref,
				FromAccountID:            acct.ID,
				BeneficiaryID:            ben.ID,
				BeneficiaryName:          ben.Name,
				BeneficiaryAccountNumber: ben.AccountNumber,
				AmountPaisa:              input.AmountPaisa,
				Note:                     input.Note,
				Status:                   StatusCompleted,
			})
			if err == nil {
				break
			}
			if !errors.Is(err, ErrDuplicateReference) || attempt == maxReferenceRetries-1 {
				return err
			}
		}

		payloadBytes, err := json.Marshal(TransferCompletedPayload{
			Version:                  1,
			TransactionID:            inserted.ID,
			Reference:                inserted.Reference,
			UserID:                   userID,
			FromAccountID:            acct.ID,
			BeneficiaryName:          inserted.BeneficiaryName,
			BeneficiaryAccountNumber: inserted.BeneficiaryAccountNumber,
			Amount:                   inserted.Amount,
			Currency:                 acct.Currency,
			Status:                   inserted.Status,
			CreatedAt:                inserted.CreatedAt.UTC().Format(time.RFC3339),
		})
		if err != nil {
			return fmt.Errorf("marshal outbox payload: %w", err)
		}

		if err := tx.InsertOutboxEvent(ctx, OutboxEventTransferCompleted, payloadBytes); err != nil {
			return err
		}

		created = inserted
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Invalidate dashboard cache ONLY after the database transaction commits.
	// Detach cancellation from the request context with a 2s timeout so a client
	// disconnecting right after commit cannot abort DEL and leave a stale balance
	// cached for up to 60s.
	if s.cache != nil {
		delCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cacheInvalidateTimeout)
		defer cancel()
		if err := s.cache.Delete(delCtx, userID); err != nil && s.logger != nil {
			s.logger.Warn("dashboard cache invalidation failed after transfer commit",
				"user_id", userID,
				"transaction_id", created.ID,
				"error", err,
			)
		}
	}

	return created, nil
}

func generateReference(now time.Time) (string, error) {
	var suffix [8]byte
	alphabetLen := big.NewInt(int64(len(refAlphabet)))
	for i := 0; i < len(suffix); i++ {
		idx, err := rand.Int(rand.Reader, alphabetLen)
		if err != nil {
			return "", err
		}
		suffix[i] = refAlphabet[idx.Int64()]
	}
	return "AX" + now.UTC().Format("20060102") + string(suffix[:]), nil
}
