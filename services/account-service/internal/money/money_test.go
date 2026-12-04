package money

import (
	"errors"
	"testing"
)

func TestParseTransferAmount(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    int64
		wantErr error
	}{
		{name: "two decimals", input: "1250.50", want: 125050},
		{name: "one decimal", input: "1250.5", want: 125050},
		{name: "whole number", input: "100", want: 10000},
		{name: "minimum positive", input: "0.01", want: 1},
		{name: "single zero before decimal valid", input: "0.50", want: 50},
		{name: "leading zero decimal", input: "0.5", want: 50},
		{name: "maximum allowed", input: "1000000.00", want: 100_000_000},
		{name: "maximum allowed no decimal", input: "1000000", want: 100_000_000},
		{name: "double zero integer rejected", input: "00", wantErr: ErrInvalidAmount},
		{name: "leading zero before non-zero rejected", input: "007.50", wantErr: ErrInvalidAmount},
		{name: "double zero before decimal rejected", input: "00.50", wantErr: ErrInvalidAmount},
		{name: "leading zero whole number rejected", input: "01", wantErr: ErrInvalidAmount},
		{name: "zero rejected", input: "0", wantErr: ErrAmountNotPositive},
		{name: "zero with decimals rejected", input: "0.00", wantErr: ErrAmountNotPositive},
		{name: "above max by one paisa", input: "1000000.01", wantErr: ErrAmountTooLarge},
		{name: "negative sign rejected", input: "-5", wantErr: ErrInvalidAmount},
		{name: "plus sign rejected", input: "+10.00", wantErr: ErrInvalidAmount},
		{name: "three decimals rejected", input: "10.999", wantErr: ErrInvalidAmount},
		{name: "exponent lowercase rejected", input: "1e3", wantErr: ErrInvalidAmount},
		{name: "exponent uppercase rejected", input: "1E3", wantErr: ErrInvalidAmount},
		{name: "leading whitespace rejected", input: " 10.00", wantErr: ErrInvalidAmount},
		{name: "trailing whitespace rejected", input: "10.00 ", wantErr: ErrInvalidAmount},
		{name: "internal whitespace rejected", input: "10 .00", wantErr: ErrInvalidAmount},
		{name: "comma separator rejected", input: "1,000.00", wantErr: ErrInvalidAmount},
		{name: "leading dot rejected", input: ".50", wantErr: ErrInvalidAmount},
		{name: "trailing dot rejected", input: "10.", wantErr: ErrInvalidAmount},
		{name: "multiple dots rejected", input: "10.0.0", wantErr: ErrInvalidAmount},
		{name: "empty rejected", input: "", wantErr: ErrInvalidAmount},
		{name: "alphabetic rejected", input: "abc", wantErr: ErrInvalidAmount},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseTransferAmount(tc.input)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("input %q: expected error %v, got %v (value=%d)", tc.input, tc.wantErr, err, got)
				}
				if tc.wantErr == ErrInvalidAmount && err.Error() != "amount must be a positive number with at most 2 decimal places" {
					t.Fatalf("unexpected ErrInvalidAmount message: %q", err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("input %q: unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("input %q: expected %d, got %d", tc.input, tc.want, got)
			}
		})
	}
}

func TestFormatPaisa(t *testing.T) {
	tests := []struct {
		paisa int64
		want  string
	}{
		{paisa: 0, want: "0.00"},
		{paisa: 1, want: "0.01"},
		{paisa: 50, want: "0.50"},
		{paisa: 125050, want: "1250.50"},
		{paisa: 100_000_000, want: "1000000.00"},
	}

	for _, tc := range tests {
		if got := FormatPaisa(tc.paisa); got != tc.want {
			t.Fatalf("FormatPaisa(%d) = %q, want %q", tc.paisa, got, tc.want)
		}
	}
}
