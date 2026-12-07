package staff

import (
	"strings"
	"testing"
	"time"
)

func TestBuildListQuery(t *testing.T) {
	fromDate := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	toDate := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	minPaisa := int64(50000)
	maxPaisa := int64(250050)

	tests := []struct {
		name              string
		filter            ListFilter
		wantCountArgs     []any
		wantListArgs      []any
		wantWhereContains []string
		forbiddenInSQL    []string
	}{
		{
			name:          "unfiltered defaults",
			filter:        ListFilter{Page: 1, PageSize: 10},
			wantCountArgs: nil,
			wantListArgs:  []any{10, 0},
		},
		{
			name: "all filters with inclusive to date",
			filter: ListFilter{
				Status:         "flagged",
				From:           &fromDate,
				To:             &toDate,
				MinAmountPaisa: &minPaisa,
				MaxAmountPaisa: &maxPaisa,
				Page:           2,
				PageSize:       25,
			},
			wantCountArgs: []any{
				"flagged",
				fromDate,
				time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC),
				"500.00",
				"2500.50",
			},
			wantListArgs: []any{
				"flagged",
				fromDate,
				time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC),
				"500.00",
				"2500.50",
				25,
				25,
			},
			wantWhereContains: []string{
				"t.status = $1",
				"t.created_at >= $2",
				"t.created_at < $3",
				"t.amount >= $4::numeric",
				"t.amount <= $5::numeric",
				"LIMIT $6 OFFSET $7",
			},
			forbiddenInSQL: []string{"flagged", "500.00", "2500.50", "2026-12-01", "2026-12-05"},
		},
		{
			name: "injection-like status stays parameterized",
			filter: ListFilter{
				Status:   "flagged' OR '1'='1",
				Page:     1,
				PageSize: 10,
			},
			wantCountArgs:     []any{"flagged' OR '1'='1"},
			wantListArgs:      []any{"flagged' OR '1'='1", 10, 0},
			wantWhereContains: []string{"t.status = $1", "LIMIT $2 OFFSET $3"},
			forbiddenInSQL:    []string{"flagged' OR '1'='1", "OR '1'='1"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			countQ, countArgs, listQ, listArgs := BuildListQuery(tc.filter)

			if len(countArgs) != len(tc.wantCountArgs) {
				t.Fatalf("countArgs len = %d, want %d", len(countArgs), len(tc.wantCountArgs))
			}
			for i := range tc.wantCountArgs {
				if countArgs[i] != tc.wantCountArgs[i] {
					t.Fatalf("countArgs[%d] = %v, want %v", i, countArgs[i], tc.wantCountArgs[i])
				}
			}

			if len(listArgs) != len(tc.wantListArgs) {
				t.Fatalf("listArgs len = %d, want %d", len(listArgs), len(tc.wantListArgs))
			}
			for i := range tc.wantListArgs {
				if listArgs[i] != tc.wantListArgs[i] {
					t.Fatalf("listArgs[%d] = %v, want %v", i, listArgs[i], tc.wantListArgs[i])
				}
			}

			for _, substr := range tc.wantWhereContains {
				if !strings.Contains(listQ, substr) {
					t.Fatalf("expected %q in listQuery:\n%s", substr, listQ)
				}
			}
			for _, forbidden := range tc.forbiddenInSQL {
				if strings.Contains(countQ, forbidden) || strings.Contains(listQ, forbidden) {
					t.Fatalf("user value %q leaked into SQL text", forbidden)
				}
			}
		})
	}
}
