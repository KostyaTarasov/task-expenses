CREATE TABLE category_limits (
  user_id BIGINT NOT NULL REFERENCES users(telegram_id),
  category TEXT NOT NULL,
  amount BIGINT NOT NULL CHECK (amount > 0),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, category)
);
