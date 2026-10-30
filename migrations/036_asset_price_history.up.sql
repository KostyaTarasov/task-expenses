CREATE TABLE asset_price_history (
  asset_type TEXT NOT NULL,
  ticker TEXT NOT NULL,
  currency TEXT NOT NULL CHECK (currency IN ('RUB','USD')),
  day DATE NOT NULL,
  price BIGINT NOT NULL CHECK (price >= 0),
  PRIMARY KEY (asset_type, ticker, currency, day)
);
