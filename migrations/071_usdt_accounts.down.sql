ALTER TABLE accounts DROP CONSTRAINT accounts_currency_check,
  ADD CONSTRAINT accounts_currency_check CHECK (currency ~ '^[A-Z]{3}$');
