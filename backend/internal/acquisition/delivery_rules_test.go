package acquisition

import "testing"

func TestDeliveryTerms(t *testing.T) {
	example := func() DeliveryTerms {
		task := RuleTask{Category: "文书", Name: "推荐信", Quantity: 2, Unit: "封", Acceptance: "核对两封推荐信", Deadline: "2027-10-10"}
		return DeliveryTerms{
			Items: []RuleItem{
				{Title: "文书与面试", Amount: "7000.0001", Tasks: []RuleTask{task, {Category: "面试", Name: "模拟面试", Quantity: 1, Unit: "次", Acceptance: "完成模拟面试", Deadline: "2027-10-10"}}},
				{Title: "赠送", Gift: true, Amount: "0", Tasks: []RuleTask{task}},
			},
			PaymentTerms: "签约时付清", Refund: RefundRules{Termination: "按课时扣费", HourlyDeduction: "1000", Outcome: "按项目退费", Tiers: []RefundTier{}},
		}
	}
	const total = "7000.0001"
	if err := example().Validate(total); err != nil {
		t.Fatal(err)
	}
	if example().Validate("") == nil {
		t.Fatal("template retained individual student's date")
	}
	if example().Validate("14000.0002") == nil {
		t.Fatal("counted a combined price twice")
	}
	for name, edit := range map[string]func(*DeliveryTerms){
		"gift charged":       func(v *DeliveryTerms) { v.Items[1].Amount = "5" },
		"free paid item":     func(v *DeliveryTerms) { v.Items[1].Gift = false },
		"no acceptance":      func(v *DeliveryTerms) { v.Items[0].Tasks[0].Acceptance = "  " },
		"invalid time":       func(v *DeliveryTerms) { v.Items[0].Tasks[1].Time = "24:00" },
		"no deadline":        func(v *DeliveryTerms) { v.Items[0].Tasks[0].Deadline = "" },
		"invalid percentage": func(v *DeliveryTerms) { v.Refund.TerminationPercent = "100.0001" },
		"invalid tier":       func(v *DeliveryTerms) { v.Refund.Tiers = []RefundTier{{Condition: "未录取", Percent: "-5"}} },
		"no tasks":           func(v *DeliveryTerms) { v.Items[1].Tasks = nil },
		"invalid units":      func(v *DeliveryTerms) { v.Items[0].Tasks[0].Quantity = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			v := example()
			edit(&v)
			if v.Validate(total) == nil {
				t.Fatal("invalid terms accepted")
			}
		})
	}
}
