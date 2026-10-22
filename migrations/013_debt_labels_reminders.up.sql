ALTER TABLE debts ADD COLUMN partner_label TEXT NOT NULL DEFAULT '';

CREATE TABLE debt_reminders (
  user_id BIGINT NOT NULL REFERENCES users(telegram_id),
  day DATE NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, day)
);
