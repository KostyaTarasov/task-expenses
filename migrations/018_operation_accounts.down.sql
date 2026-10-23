ALTER TABLE debts DROP COLUMN debtor_account_id, DROP COLUMN creditor_account_id;
ALTER TABLE deposits DROP COLUMN account_id;
ALTER TABLE holdings DROP COLUMN account_id;
