package domain

import "time"

const (
	ReceiptStatusDraft     = "draft"
	ReceiptStatusCommitted = "committed"

	ReceiptStateSetup      = "setup"
	ReceiptStateCollecting = "collecting"
	ReceiptStateReview     = "review"
	ReceiptStateCommitted  = "committed"
	ReceiptStateCancelled  = "cancelled"
	ReceiptStateExpired    = "expired"

	ReceiptModeEqual   = "equal"
	ReceiptModeItems   = "items"
	ReceiptModeAmounts = "amounts"
	ReceiptModeManual  = "manual"

	ReceiptParticipantPending   = "pending"
	ReceiptParticipantSubmitted = "submitted"
	ReceiptParticipantDeclined  = "declined"
	ReceiptParticipantRemoved   = "removed"
)

func (d ReceiptDraft) HasUnfinishedCollection() bool {
	return d.Status == ReceiptStatusDraft && d.Collaboration != nil &&
		(d.Collaboration.State == ReceiptStateCollecting || d.Collaboration.State == ReceiptStateReview)
}

func (d ReceiptDraft) CanCommit() bool {
	if d.Collaboration == nil {
		return true
	}
	if d.Collaboration.Mode == ReceiptModeManual {
		return d.Collaboration.State == ReceiptStateSetup
	}
	return d.Collaboration.State == ReceiptStateReview
}

type ReceiptCollaboration struct {
	PublishedAt *time.Time      `json:"published_at,omitempty"`
	Generation  int64           `json:"generation,omitempty"`
	OwnerName   string          `json:"owner_name"`
	Mode        string          `json:"mode"`
	State       string          `json:"state"`
	RequestID   int32           `json:"request_id"`
	Members     []ReceiptMember `json:"members"`
}

type ReceiptReminder struct {
	ReceiptID  string
	OwnerID    int64
	UserID     int64
	Generation int64
}
type ReceiptMember struct {
	Notified           bool     `json:"notified"`
	InvitationDelivery string   `json:"invitation_delivery,omitempty"`
	UserID             int64    `json:"user_id,omitempty"`
	Name               string   `json:"name"`
	Username           string   `json:"username,omitempty"`
	Submitted          bool     `json:"submitted"`
	Rejected           bool     `json:"rejected,omitempty"`
	ItemIDs            []string `json:"item_ids"`
	Amount             string   `json:"amount,omitempty"`
	Version            int64    `json:"version"`
	DebtID             int64    `json:"debt_id,omitempty"`
	UndeliveredUntil   int64    `json:"undelivered_until,omitempty"`
	ExpenseID          int64    `json:"expense_id,omitempty"`
	ShareUpdateBlocked bool     `json:"share_update_blocked,omitempty"`
}
type ReceiptParticipantView struct {
	Slot               int      `json:"slot"`
	Name               string   `json:"name"`
	Status             string   `json:"status"`
	ItemIDs            []string `json:"item_ids"`
	Amount             *Money   `json:"amount,omitempty"`
	Comment            string   `json:"comment,omitempty"`
	Version            int64    `json:"version"`
	ExpenseID          int64    `json:"expense_id,omitempty"`
	ShareUpdateBlocked bool     `json:"share_update_blocked,omitempty"`
	Notified           bool     `json:"notified,omitempty"`
	InvitationDelivery string   `json:"invitation_delivery,omitempty"`
}

const (
	ReceiptInvitationSent   = "sent"
	ReceiptInvitationFailed = "failed"
)

type ReceiptSharePreview struct {
	Amount   Money `json:"amount"`
	Revision int64 `json:"revision"`
}
type ReceiptCollaborationView struct {
	CallbackVersion int64                    `json:"-"`
	OwnerID         int64                    `json:"-"`
	PayerName       string                   `json:"payer_name"`
	ReceiptID       string                   `json:"receipt_id"`
	Revision        int64                    `json:"revision"`
	Total           Money                    `json:"total"`
	Mode            string                   `json:"mode"`
	State           string                   `json:"state"`
	Owner           bool                     `json:"owner"`
	SetupIssue      string                   `json:"setup_issue,omitempty"`
	PendingInvites  int                      `json:"pending_invites"`
	SelfSlot        int                      `json:"self_slot"`
	SelfVersion     int64                    `json:"self_version"`
	ExpiresAt       time.Time                `json:"expires_at"`
	Input           ReceiptInput             `json:"input"`
	Participants    []ReceiptParticipantView `json:"participants"`
}
type ReceiptRecipient struct {
	UserID           int64
	Name             string
	Username         string
	Slot             int
	Notified         bool
	UndeliveredUntil int64
}

type ReceiptInvitationResult struct {
	View                  ReceiptCollaborationView `json:"view"`
	Sent                  int                      `json:"sent"`
	Failed                int                      `json:"failed"`
	ForwardingMessageSent bool                     `json:"forwarding_message_sent"`
}

type ReceiptAnswer struct {
	Owner     int64
	ReceiptID string
	Name      string
	Currency  string
	Result    *ReceiptResult
	Problem   string
}

type ReceiptShareChange struct {
	UserID    int64
	ReceiptID string
	Currency  string
	Previous  Money
	Current   Money
}

type ReceiptShareDebt struct {
	Owner     int64
	Debtor    int64
	DebtID    int64
	Marker    string
	Name      string
	Currency  string
	Comment   string
	Amount    Money
	LentAt    time.Time
	AccountID *int64
	ExpenseID int64
}
