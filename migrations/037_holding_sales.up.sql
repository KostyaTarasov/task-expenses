CREATE TABLE holding_sales (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(telegram_id),
  asset_type TEXT NOT NULL CHECK (asset_type IN ('crypto','stock')),
  ticker TEXT NOT NULL CHECK (ticker ~ '^[A-Z0-9]{1,15}$'),
  quantity BIGINT NOT NULL CHECK (quantity > 0),
  proceeds BIGINT NOT NULL CHECK (proceeds >= 0),
  currency TEXT NOT NULL CHECK (currency IN ('RUB','USD')),
  sold_at DATE NOT NULL,
  comment TEXT NOT NULL DEFAULT '',
  account_id BIGINT REFERENCES accounts(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX holding_sales_user_idx ON holding_sales (user_id, asset_type, ticker);
CREATE INDEX holding_sales_account_idx ON holding_sales (account_id) WHERE account_id IS NOT NULL;
