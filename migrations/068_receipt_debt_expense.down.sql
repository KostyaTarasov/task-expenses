UPDATE debts SET debtor_paid_for=FALSE WHERE receipt_expense_id IS NOT NULL;
ALTER TABLE debts DROP COLUMN receipt_expense_id;
