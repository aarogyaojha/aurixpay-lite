package staff

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
)

type fakeRepo struct {
	statuses   map[string]string
	owners     map[string]string
	reviewedBy map[string]string
	err        error
}

func (f *fakeRepo) ListTransactions(_ context.Context, _ ListFilter) (*StaffHistoryPage, error) {
	return &StaffHistoryPage{}, nil
}

func (f *fakeRepo) UpdateStatus(_ context.Context, txID, staffUserID, nextStatus string) (*StaffTransaction, string, error) {
	if f.err != nil {
		return nil, "", f.err
	}
	cur, ok := f.statuses[txID]
	if !ok {
		return nil, "", ErrTransactionNotFound
	}
	if cur == nextStatus {
		return nil, "", ErrStatusConflict
	}
	f.statuses[txID] = nextStatus
	if f.reviewedBy == nil {
		f.reviewedBy = make(map[string]string)
	}
	f.reviewedBy[txID] = staffUserID
	return &StaffTransaction{ID: txID, Status: nextStatus}, f.owners[txID], nil
}

type fakeCache struct {
	deleted []string
	err     error
}

func (f *fakeCache) Delete(_ context.Context, userID string) error {
	f.deleted = append(f.deleted, userID)
	return f.err
}

func TestServiceUpdateStatus(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("completed to flagged invalidates cache and records reviewer", func(t *testing.T) {
		repo := &fakeRepo{
			statuses: map[string]string{"tx-1": StatusCompleted},
			owners:   map[string]string{"tx-1": "user-alice"},
		}
		cache := &fakeCache{}
		svc := NewService(repo, cache, logger)

		updated, err := svc.UpdateStatus(context.Background(), "tx-1", "staff-1", StatusFlagged)
		if err != nil {
			t.Fatalf("UpdateStatus returned error: %v", err)
		}
		if updated.Status != StatusFlagged {
			t.Fatalf("status = %q, want %q", updated.Status, StatusFlagged)
		}
		if repo.reviewedBy["tx-1"] != "staff-1" {
			t.Fatalf("reviewedBy = %q, want staff-1", repo.reviewedBy["tx-1"])
		}
		if len(cache.deleted) != 1 || cache.deleted[0] != "user-alice" {
			t.Fatalf("cache.deleted = %v, want [user-alice]", cache.deleted)
		}
	})

	t.Run("flagged to approved succeeds", func(t *testing.T) {
		repo := &fakeRepo{
			statuses: map[string]string{"tx-1": StatusFlagged},
			owners:   map[string]string{"tx-1": "user-alice"},
		}
		cache := &fakeCache{}
		svc := NewService(repo, cache, logger)

		updated, err := svc.UpdateStatus(context.Background(), "tx-1", "staff-2", StatusApproved)
		if err != nil {
			t.Fatalf("UpdateStatus returned error: %v", err)
		}
		if updated.Status != StatusApproved {
			t.Fatalf("status = %q, want %q", updated.Status, StatusApproved)
		}
	})

	t.Run("same status returns conflict and does not touch cache", func(t *testing.T) {
		repo := &fakeRepo{
			statuses: map[string]string{"tx-1": StatusFlagged},
			owners:   map[string]string{"tx-1": "user-alice"},
		}
		cache := &fakeCache{}
		svc := NewService(repo, cache, logger)

		if _, err := svc.UpdateStatus(context.Background(), "tx-1", "staff-1", StatusFlagged); !errors.Is(err, ErrStatusConflict) {
			t.Fatalf("expected ErrStatusConflict, got %v", err)
		}
		if len(cache.deleted) != 0 {
			t.Fatalf("expected no cache delete on conflict, got %v", cache.deleted)
		}
	})

	t.Run("unknown id returns not found and does not touch cache", func(t *testing.T) {
		repo := &fakeRepo{
			statuses: map[string]string{},
			owners:   map[string]string{},
		}
		cache := &fakeCache{}
		svc := NewService(repo, cache, logger)

		if _, err := svc.UpdateStatus(context.Background(), "tx-missing", "staff-1", StatusFlagged); !errors.Is(err, ErrTransactionNotFound) {
			t.Fatalf("expected ErrTransactionNotFound, got %v", err)
		}
		if len(cache.deleted) != 0 {
			t.Fatalf("expected no cache delete on not found, got %v", cache.deleted)
		}
	})

	t.Run("cache failure only logs warning and does not fail call", func(t *testing.T) {
		repo := &fakeRepo{
			statuses: map[string]string{"tx-1": StatusCompleted},
			owners:   map[string]string{"tx-1": "user-alice"},
		}
		cache := &fakeCache{err: errors.New("redis down")}
		svc := NewService(repo, cache, logger)

		updated, err := svc.UpdateStatus(context.Background(), "tx-1", "staff-1", StatusFlagged)
		if err != nil {
			t.Fatalf("expected nil error on cache failure, got %v", err)
		}
		if updated.Status != StatusFlagged {
			t.Fatalf("status = %q, want %q", updated.Status, StatusFlagged)
		}
	})
}
