package acquisition

import "testing"

func TestSalesCollection(t *testing.T) {
	const total = "999999999999999999.9999"
	good := Collection{Company: "测试公司", AccountType: "公户", EvidenceID: "12345678-1234-4321-8123-123456789abc", Installments: []Installment{
		{Time: "2026-12-01T16:30", Amount: "999999999999999999.9998", Received: true},
		{Time: "2027-01-01T15:30", Amount: "0.0001"},
	}}
	if err := checkCollection(good, total); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		edit func(*Collection)
	}{
		{"mismatch", func(c *Collection) { c.Installments[1].Amount = "0.0002" }},
		{"invalid date", func(c *Collection) { c.Installments[0].Time = "2026-02-30T16:30" }},
		{"private without explanation", func(c *Collection) { c.AccountType = "私户" }},
		{"missing evidence", func(c *Collection) { c.EvidenceID = "" }},
		{"empty row", func(c *Collection) { c.Installments[1].Amount = "0"; c.Installments[0].Amount = total }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := good
			bad.Installments = append([]Installment(nil), good.Installments...)
			tc.edit(&bad)
			if checkCollection(bad, total) == nil {
				t.Fatal("invalid declaration accepted")
			}
		})
	}
}
