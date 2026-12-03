package beneficiary

import "context"

// Service coordinates beneficiary operations scoped to the caller.
type Service struct {
	repo Repository
}

// NewService constructs a beneficiary Service backed by repo.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// List returns the caller's saved beneficiaries.
func (s *Service) List(ctx context.Context, userID string) ([]Beneficiary, error) {
	return s.repo.ListByUser(ctx, userID)
}

// Create stores a new saved beneficiary for the caller.
func (s *Service) Create(ctx context.Context, userID string, input CreateInput) (*Beneficiary, error) {
	return s.repo.Create(ctx, userID, input)
}

// Delete removes a beneficiary owned by the caller.
// Foreign and missing IDs both surface as ErrNotFound rather than forbidden so
// callers cannot enumerate another user's beneficiary UUIDs.
func (s *Service) Delete(ctx context.Context, userID, beneficiaryID string) error {
	return s.repo.Delete(ctx, userID, beneficiaryID)
}
