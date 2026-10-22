-- Дополнительные счета пользователя в любой валюте. Основной рублёвый счёт в таблице не хранится:
-- на нём учитываются все операции без account_id, а его остаток — свободные деньги за вычетом остальных счетов.
CREATE TABLE accounts (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(telegram_id),
  name TEXT NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 40),
  currency TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  opening_balance BIGINT NOT NULL DEFAULT 0 CHECK (opening_balance >= 0),
  -- Стартовый остаток в рублях по курсу ЦБ на opened_at.
  opening_rub BIGINT NOT NULL DEFAULT 0 CHECK (opening_rub >= 0),
  -- По умолчанию стартовый остаток считается перенесённым с основного счёта: эти деньги уже были
  -- в стартовых накоплениях или доходах. true — новые деньги, они добавляются к стартовым накоплениям.
  opening_untracked BOOLEAN NOT NULL DEFAULT false,
  opened_at DATE NOT NULL,
  archived BOOLEAN NOT NULL DEFAULT false,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX accounts_user_idx ON accounts (user_id);
CREATE UNIQUE INDEX accounts_user_name_idx ON accounts (user_id, lower(name)) WHERE NOT archived;

-- Переводы и обмен валют между счетами. Это не доход и не расход: разница между from_rub и to_rub
-- (по курсу ЦБ на день перевода) записывается отдельным расходом или доходом со ссылкой на перевод.
CREATE TABLE transfers (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(telegram_id),
  from_account_id BIGINT REFERENCES accounts(id),
  to_account_id BIGINT REFERENCES accounts(id),
  amount BIGINT NOT NULL CHECK (amount > 0),
  fee BIGINT NOT NULL DEFAULT 0 CHECK (fee >= 0),
  received BIGINT NOT NULL CHECK (received > 0),
  rate BIGINT CHECK (rate IS NULL OR rate > 0),
  from_rub BIGINT NOT NULL CHECK (from_rub >= 0),
  to_rub BIGINT NOT NULL CHECK (to_rub >= 0),
  made_at DATE NOT NULL,
  comment TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (from_account_id IS DISTINCT FROM to_account_id)
);

CREATE INDEX transfers_user_made_idx ON transfers (user_id, made_at DESC);
CREATE INDEX transfers_from_idx ON transfers (from_account_id);
CREATE INDEX transfers_to_idx ON transfers (to_account_id);

ALTER TABLE expenses
  ADD COLUMN account_id BIGINT REFERENCES accounts(id),
  ADD COLUMN account_amount BIGINT CHECK (account_amount > 0),
  ADD COLUMN transfer_id BIGINT REFERENCES transfers(id) ON DELETE CASCADE,
  ADD CONSTRAINT expenses_account_pair_check CHECK ((account_id IS NULL) = (account_amount IS NULL));
CREATE INDEX expenses_account_idx ON expenses (account_id) WHERE account_id IS NOT NULL;

ALTER TABLE incomes
  ADD COLUMN account_id BIGINT REFERENCES accounts(id),
  ADD COLUMN account_amount BIGINT CHECK (account_amount > 0),
  ADD COLUMN transfer_id BIGINT REFERENCES transfers(id) ON DELETE CASCADE,
  ADD CONSTRAINT incomes_account_pair_check CHECK ((account_id IS NULL) = (account_amount IS NULL));
CREATE INDEX incomes_account_idx ON incomes (account_id) WHERE account_id IS NOT NULL;

ALTER TABLE expenses DROP CONSTRAINT expenses_category_check;
ALTER TABLE expenses ADD CONSTRAINT expenses_category_check CHECK (category IN (
  'продукты','транспорт','фастфуд и перекусы','кафе и рестораны','здоровье и аптека','личное','развлечения',
  'сигареты','красота и уход','связь и интернет','подарки','одежда и обувь','прочее и непредвиденное',
  'жильё и ЖКХ','покупки и хотелки','налоги','техника','путешествия','автомобиль',
  'бизнес: закупка','бизнес: реклама и услуги','комиссии переводов'
));
