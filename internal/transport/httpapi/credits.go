package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type CreditResponse struct {
	UserID int64 `json:"user_id"`
	domain.Credit
	NextDueAt domain.Date `json:"next_due_at"`
}

func (a *API) creditResponse(userID int64, credit domain.Credit) CreditResponse {
	return CreditResponse{UserID: userID, Credit: credit, NextDueAt: domain.Date{Time: credit.NextDueAt(a.service.Today())}}
}

type creditInput struct {
	UserID int64           `json:"user_id"`
	Name   *string         `json:"name"`
	Amount json.RawMessage `json:"amount"`
	DueDay *int            `json:"due_day"`
	Active *bool           `json:"active"`
}

func (a *API) listCredits(w http.ResponseWriter, r *http.Request) {
	input, err := a.parseListParameters(r)
	if err != nil {
		a.error(w, err)
		return
	}
	owners := []int64{}
	if input.UserID != nil {
		owners = append(owners, *input.UserID)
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
	result := itemsResponse[[]CreditResponse]{Items: []CreditResponse{}}
	for _, userID := range owners {
		credits, err := a.credits.List(r.Context(), userID, true)
		if err != nil {
			a.error(w, err)
			return
		}
		for _, item := range credits {
			result.Items = append(result.Items, a.creditResponse(userID, item))
		}
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) createCredit(w http.ResponseWriter, r *http.Request) {
	var input creditInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	if input.Name == nil || input.DueDay == nil {
		a.error(w, fmt.Errorf("%w: укажите название кредита и день платежа", domain.ErrValidation))
		return
	}
	amount, err := domain.ParseMoneyJSON(input.Amount)
	if err != nil {
		a.error(w, err)
		return
	}
	userID := input.UserID
	if self := a.scope(r); self != nil {
		userID = *self
	}
	item, err := a.credits.Create(r.Context(), domain.CreateCredit{
		UserID: userID, Name: *input.Name, Amount: amount, DueDay: *input.DueDay,
	})
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, a.creditResponse(userID, item))
}

func (a *API) updateCredit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		a.error(w, err)
		return
	}
	var input creditInput
	if err := decode(w, r, &input); err != nil {
		a.error(w, err)
		return
	}
	userID := input.UserID
	if self := a.scope(r); self != nil {
		userID = *self
	}
	if userID <= 0 {
		a.error(w, fmt.Errorf("%w: укажите user_id", domain.ErrValidation))
		return
	}
	update := domain.UpdateCredit{Name: input.Name, DueDay: input.DueDay, Active: input.Active}
	if input.Amount != nil {
		amount, err := domain.ParseMoneyJSON(input.Amount)
		if err != nil {
			a.error(w, err)
			return
		}
		update.Amount = &amount
	}
	item, err := a.credits.Update(r.Context(), id, userID, update)
	if err != nil {
		a.error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.creditResponse(userID, item))
}
