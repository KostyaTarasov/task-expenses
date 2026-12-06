package domain

type StatementDraftRow struct {
	Kind      string `json:"kind"`
	Amount    Money  `json:"amount"`
	Currency  string `json:"currency"`
	Category  string `json:"category"`
	Date      string `json:"date"`
	Comment   string `json:"comment"`
	AccountID *int64 `json:"account_id,omitempty"`
}

type StatementDraft struct {
	Rows    []StatementDraftRow `json:"rows"`
	Skipped int                 `json:"skipped"`
	Saved   bool                `json:"saved"`
}
