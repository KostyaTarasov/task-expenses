package httpapi

import (
	"net/http"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type DebtResponse struct {
	UserID int64 `json:"user_id"`
	domain.Debt
}

type DebtListResponse struct {
	Items              []DebtResponse                  `json:"items"`
	Settlements        []DebtSettlementResponse        `json:"settlements"`
	SettlementRequests []DebtSettlementRequestResponse `json:"settlement_requests"`
	OwedToMe           domain.Money                    `json:"owed_to_me_rub"`
	IOwe               domain.Money                    `json:"i_owe_rub"`
	Warning            string                          `json:"warning,omitempty"`
}

type DebtSettlementResponse struct {
	UserID int64 `json:"user_id"`
	domain.DebtSettlement
}

type DebtSettlementRequestResponse struct {
	UserID int64 `json:"user_id"`
	domain.DebtSettlementRequest
}

func (a *API) listDebts(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	var owners []int64
	if input.UserID != nil {
		owners = []int64{*input.UserID}
	} else {
		users, err := a.service.Users(r.Context())
		if err != nil {
			a.error(w, err)
			return
		}
		for _, user := range users {
			owners = append(owners, user.TelegramID)
		}
	}
	result := DebtListResponse{
		Items: []DebtResponse{}, Settlements: []DebtSettlementResponse{},
		SettlementRequests: []DebtSettlementRequestResponse{},
	}
	closed := r.URL.Query().Get("closed") == "true"
	for _, owner := range owners {
		list, err := a.debts.List(r.Context(), domain.DebtFilter{UserID: owner, IncludeClosed: closed})
		if err != nil {
			a.error(w, err)
			return
		}
		for _, d := range list.Items {
			result.Items = append(result.Items, DebtResponse{UserID: owner, Debt: d})
		}
		for _, d := range list.Outgoing {
			result.Items = append(result.Items, DebtResponse{UserID: owner, Debt: d})
		}
		for _, settlement := range list.Settlements {
			result.Settlements = append(result.Settlements, DebtSettlementResponse{UserID: owner, DebtSettlement: settlement})
		}
		for _, request := range list.SettlementRequests {
			result.SettlementRequests = append(result.SettlementRequests, DebtSettlementRequestResponse{UserID: owner, DebtSettlementRequest: request})
		}
		result.OwedToMe += list.OwedToMe
		result.IOwe += list.IOwe
		if list.Warning != "" {
			result.Warning = list.Warning
		}
	}
	for i := range result.Items {
		result.Items[i].Comment = domain.SettlementCommentLines(result.Items[i].Comment)
	}
	writeJSON(w, http.StatusOK, result)
}
