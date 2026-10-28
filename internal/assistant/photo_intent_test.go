package assistant

import (
	"context"
	"testing"
)

func TestPhotoIntentRestrictsFinancialWrites(t *testing.T) {
	for _, intent := range []string{"expense", "income", "debt", "investments"} {
		ctx := WithPhotoIntent(context.Background(), intent)
		for _, name := range []string{"add_expense", "add_income", "add_debt", "update_holding", "set_holding_quantity", "delete_expense", "delete_debt", "add_transfer", "repay_debt", "list_debts", "get_debt"} {
			want := name == "list_debts" || name == "get_debt" ||
				intent == "expense" && name == "add_expense" ||
				intent == "income" && name == "add_income" ||
				intent == "debt" && name == "add_debt"
			if got := photoToolAllowed(ctx, name); got != want {
				t.Fatalf("%s: %s allowed=%v, want %v", intent, name, got, want)
			}
		}
	}
}
