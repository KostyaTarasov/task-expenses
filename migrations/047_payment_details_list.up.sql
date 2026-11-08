CREATE TABLE payment_details (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(telegram_id),
  bank TEXT NOT NULL,
  number TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (user_id, number)
);

INSERT INTO payment_details (user_id, bank, number)
SELECT telegram_id, payment_bank, payment_number FROM users WHERE payment_number <> '';

ALTER TABLE users DROP COLUMN payment_bank, DROP COLUMN payment_number;
