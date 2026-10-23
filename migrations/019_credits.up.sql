CREATE TABLE credits (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(telegram_id),
  name TEXT NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 80),
  amount BIGINT NOT NULL CHECK (amount > 0),
  due_day SMALLINT NOT NULL CHECK (due_day BETWEEN 1 AND 31),
  active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX credits_user_active_idx ON credits (user_id, id) WHERE active;

CREATE TABLE credit_payments (
  id BIGSERIAL PRIMARY KEY,
  credit_id BIGINT NOT NULL REFERENCES credits(id) ON DELETE CASCADE,
  period DATE NOT NULL,
  due_at DATE NOT NULL,
  credit_name TEXT NOT NULL,
  amount BIGINT NOT NULL CHECK (amount > 0),
  status TEXT NOT NULL CHECK (status IN ('pending','sending','sent','paid','failed')),
  attempts SMALLINT NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 3),
  next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  lease_until TIMESTAMPTZ,
  expense_id BIGINT UNIQUE REFERENCES expenses(id) ON DELETE RESTRICT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (credit_id, period),
  CHECK ((status = 'paid') = (expense_id IS NOT NULL))
);

CREATE INDEX credit_payments_due_idx ON credit_payments (due_at, next_attempt_at)
  WHERE status IN ('pending','sending');

ALTER TABLE expenses DROP CONSTRAINT expenses_category_check;
ALTER TABLE expenses ADD CONSTRAINT expenses_category_check CHECK (category IN (
  'продукты','транспорт','фастфуд и перекусы','кафе и рестораны','здоровье и аптека','личное','развлечения',
  'сигареты','красота и уход','связь и интернет','подарки','одежда и обувь','прочее и непредвиденное',
  'жильё и ЖКХ','покупки и хотелки','налоги','техника','путешествия','автомобиль',
  'бизнес: закупка','бизнес: реклама и услуги','комиссии переводов','кредиты'
));
