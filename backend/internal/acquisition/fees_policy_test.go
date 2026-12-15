package acquisition

import (
	"strings"
	"testing"
)

// Deliberately synthetic. An omitted precision is not an approval to round to
// integers, and encoding/json must not silently replace an approved rate.
func TestFeePolicyRejectsAmbiguousAmountsAndBeneficiaries(t *testing.T) {
	const input = `{"departmentId":"86023d87-ea97-40ed-8688-d1279ba8d9c7","origin":"sales","currency":"CNY","version":"fixture-v1","approvalRef":"TEST-ONLY","effectiveFrom":"2026-01-01","precision":0,"rounding":"half_up","lines":[{"key":"line","category":"sales","group":"personnel","payee":"seller","basis":"contract_amount","rate":"0.00000001"}]}`
	p, err := readFeePolicy(strings.NewReader(input))
	if err != nil || p.Precision == nil || *p.Precision != 0 || p.Lines[0].Rate != "0.00000001" {
		t.Fatalf("explicit integer precision and smallest supported fraction: got %v, %v", p, err)
	}
	for _, tc := range []struct{ name, old, new string }{
		{"missingPrecision", `,"precision":0`, ``},
		{"wrongOrigin", `"seller"`, `"blogger"`},
		{"missingBeneficiary", `"seller"`, `"explicit"`},
		{"excessPrecision", `0.00000001`, `0.000000001`},
		{"exponent", `0.00000001`, `1e-8`},
		{"silentZero", `0.00000001`, `0.00000000`},
		{"unquotedRate", `"0.00000001"`, `0.00000001`},
		{"duplicateRate", `"rate":"0.00000001"`, `"rate":"0.00000001","Rate":"1"`},
		{"emptyInterval", `"effectiveFrom":"2026-01-01"`, `"effectiveFrom":"2026-01-01","effectiveUntil":"2026-01-01"`},
		{"unsupportedBasis", `contract_amount`, `quoted_amount`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := readFeePolicy(strings.NewReader(strings.Replace(input, tc.old, tc.new, 1))); err == nil {
				t.Fatal("invalid policy accepted")
			}
		})
	}
}
