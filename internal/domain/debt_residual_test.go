package domain

import "testing"

func TestSettlementResidual(t *testing.T) {
	base := DebtSettlementRequest{CreatorID: 1, CounterpartyID: 2}
	cases := []struct {
		name     string
		edit     func(*DebtSettlementRequest)
		creditor int64
		debtor   int64
		amount   Money
		currency string
		ok       bool
	}{
		{"net zero", func(r *DebtSettlementRequest) { r.Kind = SettlementNet }, 0, 0, 0, "", false},
		{"net owed to creator", func(r *DebtSettlementRequest) { r.Kind, r.NetRUB = SettlementNet, 500 }, 1, 2, 500, "RUB", true},
		{"net creator owes", func(r *DebtSettlementRequest) { r.Kind, r.NetRUB = SettlementNet, -500 }, 2, 1, 500, "RUB", true},
		{"net in currency", func(r *DebtSettlementRequest) {
			r.Kind, r.NetRUB, r.ResidualAmount, r.ResidualCurrency, r.ResidualDirection = SettlementNet, -900, 10, "USD", IOwe
		}, 2, 1, 10, "USD", true},
		{"net currency without amount", func(r *DebtSettlementRequest) {
			r.Kind, r.NetRUB, r.ResidualCurrency = SettlementNet, 500, "USD"
		}, 0, 0, 0, "", false},
		{"balance owed to creator", func(r *DebtSettlementRequest) {
			r.Kind, r.ResidualAmount, r.ResidualCurrency, r.ResidualDirection = SettlementBalance, 7, "EUR", OwedToMe
		}, 1, 2, 7, "EUR", true},
		{"balance zero", func(r *DebtSettlementRequest) { r.Kind, r.NetRUB = SettlementBalance, 500 }, 0, 0, 0, "", false},
		{"increase", func(r *DebtSettlementRequest) { r.Kind, r.NetRUB, r.ResidualAmount = SettlementIncrease, 500, 5 }, 0, 0, 0, "", false},
	}
	for _, c := range cases {
		r := base
		c.edit(&r)
		creditor, debtor, amount, currency, ok := r.Residual()
		if creditor != c.creditor || debtor != c.debtor || amount != c.amount || currency != c.currency || ok != c.ok {
			t.Errorf("%s: got %d %d %d %q %v", c.name, creditor, debtor, amount, currency, ok)
		}
	}
}
