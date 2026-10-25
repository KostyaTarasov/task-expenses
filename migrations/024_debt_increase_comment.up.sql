-- Комментарий добавления к общему долгу: при подтверждении он дописывается к комментарию долга.
ALTER TABLE debt_settlement_requests ADD COLUMN comment TEXT NOT NULL DEFAULT '';
