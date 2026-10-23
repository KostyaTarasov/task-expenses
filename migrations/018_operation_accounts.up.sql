-- Счёт, через который прошли деньги покупки, вклада или долга; NULL — основной рублёвый счёт.
-- У долга свой счёт у каждой стороны: кредитор и должник могут держать деньги в разных местах.
ALTER TABLE holdings ADD COLUMN account_id BIGINT REFERENCES accounts(id);
ALTER TABLE deposits ADD COLUMN account_id BIGINT REFERENCES accounts(id);
ALTER TABLE debts
  ADD COLUMN creditor_account_id BIGINT REFERENCES accounts(id),
  ADD COLUMN debtor_account_id BIGINT REFERENCES accounts(id);

CREATE INDEX holdings_account_idx ON holdings (account_id) WHERE account_id IS NOT NULL;
CREATE INDEX deposits_account_idx ON deposits (account_id) WHERE account_id IS NOT NULL;
CREATE INDEX debts_creditor_account_idx ON debts (creditor_account_id) WHERE creditor_account_id IS NOT NULL;
CREATE INDEX debts_debtor_account_idx ON debts (debtor_account_id) WHERE debtor_account_id IS NOT NULL;
