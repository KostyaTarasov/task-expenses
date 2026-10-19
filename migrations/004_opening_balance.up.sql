-- Деньги на руках к началу учёта. Вклады и активы, купленные до started_at, считаются уже имевшимися
-- и не вычитаются из свободных денег. Без started_at началом учёта считается дата первого сообщения боту.
ALTER TABLE users
  ADD COLUMN opening_cash BIGINT NOT NULL DEFAULT 0 CHECK (opening_cash >= 0),
  ADD COLUMN started_at DATE;
