package notification

import "testing"

func TestFormatTransferBody(t *testing.T) {
	tests := []struct {
		name        string
		amount      string
		currency    string
		beneficiary string
		reference   string
		want        string
	}{
		{
			name:        "NPR transfer",
			amount:      "1250.50",
			currency:    "NPR",
			beneficiary: "Ramesh Adhikari",
			reference:   "AX123",
			want:        "NPR 1250.50 sent to Ramesh Adhikari (ref AX123)",
		},
		{
			name:        "zero padded decimal remains a string",
			amount:      "0.05",
			currency:    "NPR",
			beneficiary: "A Recipient",
			reference:   "AX456",
			want:        "NPR 0.05 sent to A Recipient (ref AX456)",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FormatTransferBody(tc.amount, tc.currency, tc.beneficiary, tc.reference)
			if got != tc.want {
				t.Fatalf("FormatTransferBody() = %q, want %q", got, tc.want)
			}
		})
	}
}
