package postgres

import (
	"testing"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

func TestSameDepositEventUsesMoneyAndCalendarDay(t *testing.T) {
	day := time.Date(2026, 11, 5, 0, 0, 0, 0, time.FixedZone("Tbilisi", 4*60*60))
	request := domain.CreateDepositEvent{Kind: domain.DepositTopUp, Amount: 5000, HappenedAt: day}
	event := domain.DepositEvent{Kind: domain.DepositTopUp, Amount: 5000, HappenedAt: domain.Date{Time: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)}}
	if !sameDepositEvent(request, event) {
		t.Fatal("same operation with different time zones was rejected")
	}
	request.Amount++
	if sameDepositEvent(request, event) {
		t.Fatal("changed amount accepted with the same key")
	}
	request.Amount--
	request.HappenedAt = request.HappenedAt.AddDate(0, 0, 1)
	if sameDepositEvent(request, event) {
		t.Fatal("changed date accepted with the same key")
	}
}
