ALTER TABLE users ADD COLUMN payment_bank text NOT NULL DEFAULT '', ADD COLUMN payment_number text NOT NULL DEFAULT '', ADD COLUMN payment_prompted boolean NOT NULL DEFAULT false;
