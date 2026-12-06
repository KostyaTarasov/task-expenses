package domain

type InvestmentPhotoDraft struct {
	InvestmentPhotoFields
	Kind            string   `json:"kind"`
	Currency        Currency `json:"currency"`
	AccountCurrency string   `json:"account_currency"`
	Saved           bool     `json:"saved"`
}

type InvestmentPhotoFields struct {
	Ticker    string `json:"ticker"`
	Quantity  string `json:"quantity"`
	Amount    string `json:"amount"`
	Date      string `json:"date"`
	Comment   string `json:"comment"`
	AccountID *int64 `json:"account_id,omitempty"`
}
