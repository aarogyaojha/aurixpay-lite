// Package txsearch implements customer transaction search with OpenSearch primary and PostgreSQL fallback.
package txsearch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/money"
	"github.com/aarogyaojha/aurixpay-lite/services/account-service/internal/transaction"
)

const (
	// MaxQueryLength is the maximum allowed character length for a trimmed search query.
	MaxQueryLength = 100

	// MaxWindow is the maximum allowed offset + limit window for paginated search.
	MaxWindow = 10000

	// BackendOpenSearch identifies results served by OpenSearch.
	BackendOpenSearch = "opensearch"

	// BackendPostgres identifies results served by the PostgreSQL fallback.
	BackendPostgres = "postgres"

	maxPhraseExpansions = 50
)

var (
	// ErrQueryTooLong indicates the trimmed search query exceeds MaxQueryLength characters.
	ErrQueryTooLong = errors.New("search query must be at most 100 characters")

	// ErrWindowExceeded indicates page * pageSize exceeds MaxWindow.
	ErrWindowExceeded = errors.New("search pagination window exceeds 10000 results")
)

// IndexHits holds the matching document ids and total hit count from OpenSearch.
type IndexHits struct {
	IDs   []string
	Total int
}

// IndexSearcher executes an OpenSearch query body and returns matching transaction ids.
type IndexSearcher interface {
	Search(ctx context.Context, body []byte) (IndexHits, error)
}

// Hydrator fetches authoritative transaction rows from PostgreSQL for a set of ids.
type Hydrator interface {
	HydrateByIDs(ctx context.Context, userID string, ids []string) ([]transaction.Transaction, error)
}

// FallbackSearcher runs a parameterized PostgreSQL search when OpenSearch is unavailable.
type FallbackSearcher interface {
	SearchByUser(ctx context.Context, userID, q string, amountPaisa *int64, page, pageSize int) (*transaction.HistoryPage, error)
}

// Result bundles the paginated search response with the backend that served it.
type Result struct {
	Page    *transaction.HistoryPage
	Backend string
}

// Service coordinates OpenSearch queries, PostgreSQL hydration, and fallback search.
type Service struct {
	index    IndexSearcher
	hydrator Hydrator
	fallback FallbackSearcher
	timeout  time.Duration
	logger   *slog.Logger
}

// NewService constructs a transaction search Service.
func NewService(
	index IndexSearcher,
	hydrator Hydrator,
	fallback FallbackSearcher,
	timeout time.Duration,
	logger *slog.Logger,
) *Service {
	return &Service{
		index:    index,
		hydrator: hydrator,
		fallback: fallback,
		timeout:  timeout,
		logger:   logger,
	}
}

// Search queries OpenSearch first, hydrates matching rows from PostgreSQL, and falls back
// to PostgreSQL when OpenSearch errors or exceeds the configured search timeout.
func (s *Service) Search(ctx context.Context, userID, rawQ string, page, pageSize int) (*Result, error) {
	q := strings.TrimSpace(rawQ)
	if utf8.RuneCountInString(q) > MaxQueryLength {
		return nil, ErrQueryTooLong
	}

	from := (page - 1) * pageSize
	if from+pageSize > MaxWindow {
		return nil, ErrWindowExceeded
	}

	body, err := BuildSearchBody(userID, q, page, pageSize)
	if err != nil {
		return nil, fmt.Errorf("build search query: %w", err)
	}

	searchCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	hits, err := s.index.Search(searchCtx, body)
	if err == nil {
		if len(hits.IDs) == 0 {
			return &Result{
				Page: &transaction.HistoryPage{
					Items:    make([]transaction.Transaction, 0),
					Page:     page,
					PageSize: pageSize,
					Total:    hits.Total,
				},
				Backend: BackendOpenSearch,
			}, nil
		}

		// Hydrate from PostgreSQL so status is fresh from the source of truth
		// and authorization never rests on the index.
		rows, hydrateErr := s.hydrator.HydrateByIDs(ctx, userID, hits.IDs)
		if hydrateErr != nil {
			return nil, fmt.Errorf("hydrate search results: %w", hydrateErr)
		}

		byID := make(map[string]transaction.Transaction, len(rows))
		for _, row := range rows {
			byID[row.ID] = row
		}

		ordered := make([]transaction.Transaction, 0, len(rows))
		for _, id := range hits.IDs {
			if row, ok := byID[id]; ok {
				ordered = append(ordered, row)
			}
		}

		return &Result{
			Page: &transaction.HistoryPage{
				Items:    ordered,
				Page:     page,
				PageSize: pageSize,
				Total:    hits.Total,
			},
			Backend: BackendOpenSearch,
		}, nil
	}

	if s.logger != nil {
		s.logger.Warn("opensearch search failed, falling back to postgres",
			"user_id", userID,
			"error", err,
		)
	}

	var amountPaisa *int64
	if parsed, parseErr := money.ParseTransferAmount(q); parseErr == nil {
		amountPaisa = &parsed
	}

	fallbackPage, fallbackErr := s.fallback.SearchByUser(ctx, userID, q, amountPaisa, page, pageSize)
	if fallbackErr != nil {
		return nil, fmt.Errorf("postgres fallback search: %w", fallbackErr)
	}

	return &Result{
		Page:    fallbackPage,
		Backend: BackendPostgres,
	}, nil
}

// BuildSearchBody constructs the OpenSearch JSON request body using structured Go maps.
func BuildSearchBody(userID, q string, page, pageSize int) ([]byte, error) {
	from := (page - 1) * pageSize
	if from+pageSize > MaxWindow {
		return nil, ErrWindowExceeded
	}

	upperQ := strings.ToUpper(q)
	should := []map[string]any{
		{
			"match_phrase_prefix": map[string]any{
				"beneficiaryName": map[string]any{
					"query":          q,
					"max_expansions": maxPhraseExpansions,
				},
			},
		},
		{
			"term": map[string]any{
				"reference": upperQ,
			},
		},
		{
			"prefix": map[string]any{
				"reference": upperQ,
			},
		},
	}

	if paisa, err := money.ParseTransferAmount(q); err == nil {
		should = append(should, map[string]any{
			"term": map[string]any{
				"amount": money.FormatPaisa(paisa),
			},
		})
	}

	body := map[string]any{
		"from":             from,
		"size":             pageSize,
		"track_total_hits": true,
		"query": map[string]any{
			"bool": map[string]any{
				"filter": []map[string]any{
					{"term": map[string]any{"userId": userID}},
				},
				"should":               should,
				"minimum_should_match": 1,
			},
		},
		"sort": []map[string]any{
			{"createdAt": map[string]any{"order": "desc"}},
			{"transactionId": map[string]any{"order": "desc"}},
		},
	}

	return json.Marshal(body)
}

// EscapeLike escapes \, %, and _ for parameterized SQL LIKE and ILIKE patterns using ESCAPE '\'.
func EscapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
