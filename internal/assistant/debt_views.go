package assistant

import (
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type debtListArgs struct {
	IncludeClosed bool   `json:"include_closed"`
	Counterparty  string `json:"counterparty"`
	ID            int64  `json:"id"`
	Limit         int    `json:"limit"`
	Offset        int    `json:"offset"`
	PaymentOffset *int   `json:"payment_offset"`
}

type debtSummary struct {
	ID           int64                `json:"id"`
	Counterparty string               `json:"counterparty"`
	Account      string               `json:"account,omitempty"`
	Direction    domain.DebtDirection `json:"direction"`
	Status       domain.DebtStatus    `json:"status"`
	Currency     string               `json:"currency"`
	Amount       domain.Money         `json:"amount"`
	Remaining    domain.Money         `json:"remaining"`
	RemainingRUB *domain.Money        `json:"remaining_rub,omitempty"`
	Repaid       domain.Money         `json:"repaid,omitempty"`
	Unconfirmed  domain.Money         `json:"awaiting_confirmation,omitempty"`
	LentAt       domain.Date          `json:"lent_at"`
	DueAt        *domain.Date         `json:"due_at,omitempty"`
	Comment      string               `json:"comment,omitempty"`
	PaymentCount int                  `json:"payments_total_count,omitempty"`
	AlsoCalled   []string             `json:"also_called,omitempty"`
}

func debtView(d domain.Debt) debtSummary {
	return debtSummary{ID: d.ID, Counterparty: d.Counterparty, Account: d.Account, Direction: d.Direction, Status: d.Status, Currency: d.Currency, Amount: d.Amount, Remaining: d.Remaining, RemainingRUB: d.RemainingRUB, Repaid: d.Repaid, Unconfirmed: d.Unconfirmed, LentAt: d.LentAt, DueAt: d.DueAt, Comment: d.Comment, PaymentCount: len(d.Payments)}
}

func debtListView(list domain.DebtList, in debtListArgs, userID int64, aliases map[int64][]string) map[string]any {
	groups := []struct {
		name  string
		debts []domain.Debt
	}{{"items", list.Items}, {"outgoing", list.Outgoing}, {"unsent", list.Unsent}, {"invites", list.Invites}}
	out := map[string]any{"items": []debtSummary{}, "outgoing": []debtSummary{}, "unsent": []debtSummary{}, "invites": []debtSummary{}, "settlement_requests": []domain.DebtSettlementRequest{}, "owed_to_me_rub": list.OwedToMe, "i_owe_rub": list.IOwe, "offset": in.Offset, "limit": in.Limit}
	name := strings.ToLower(strings.TrimSpace(in.Counterparty))
	direct := func(d domain.Debt) bool {
		return strings.Contains(strings.ToLower(d.Counterparty), name) || strings.Contains(strings.ToLower(d.Account), name)
	}
	fuzzy := name != ""
	for _, group := range groups {
		for _, d := range group.debts {
			fuzzy = fuzzy && !direct(d)
		}
	}
	matches := func(d domain.Debt) bool {
		if name == "" || direct(d) {
			return true
		}
		return fuzzy && mentionsName(name, append([]string{d.Counterparty, d.Account}, aliases[d.Other(userID)]...)...)
	}
	count := 0
	var owed, owe domain.Money
	for _, group := range groups {
		rows := []debtSummary{}
		for _, d := range group.debts {
			if !matches(d) {
				continue
			}
			if group.name == "items" && d.RemainingRUB != nil {
				if d.Direction == domain.OwedToMe {
					owed += *d.RemainingRUB
				} else {
					owe += *d.RemainingRUB
				}
			}
			if count >= in.Offset && count-in.Offset < in.Limit {
				row := debtView(d)
				for _, alias := range aliases[d.Other(userID)] {
					if !strings.EqualFold(alias, d.Counterparty) && !strings.EqualFold(alias, d.Account) {
						row.AlsoCalled = append(row.AlsoCalled, alias)
					}
				}
				rows = append(rows, row)
			}
			count++
		}
		out[group.name] = rows
	}
	requests := []domain.DebtSettlementRequest{}
	for _, request := range list.SettlementRequests {
		if name != "" && !strings.Contains(strings.ToLower(request.Counterparty), name) {
			continue
		}
		if count >= in.Offset && count-in.Offset < in.Limit {
			requests = append(requests, request)
		}
		count++
	}
	out["settlement_requests"] = requests
	out["total_count"] = count
	out["more"] = in.Offset+in.Limit < count
	out["next_offset"] = min(in.Offset+in.Limit, count)
	if name != "" {
		out["owed_to_me_rub"], out["i_owe_rub"] = owed, owe
	}
	if list.Warning != "" {
		out["warning"] = list.Warning
	}
	return out
}
