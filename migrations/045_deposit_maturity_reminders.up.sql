ALTER TABLE deposits ADD COLUMN maturity_reminded_on date, ADD COLUMN maturity_snoozed boolean NOT NULL DEFAULT false;
