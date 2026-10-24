-- Последний день, за который бот уже завёл напоминания о кредитах: пропущенные из-за простоя дни после него
-- досылаются, а уже обработанные — нет.
CREATE TABLE credit_reminder_state (
  id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
  last_day DATE NOT NULL
);
INSERT INTO credit_reminder_state (last_day) VALUES (current_date - 1);
