ALTER TABLE users
  ADD COLUMN input_currency_account_id BIGINT REFERENCES accounts(id) ON DELETE SET NULL,
  ADD COLUMN input_currency_pending BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE users ALTER COLUMN input_currency_pending SET DEFAULT TRUE;
