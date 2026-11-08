ALTER TABLE users ADD COLUMN payment_bank text NOT NULL DEFAULT '', ADD COLUMN payment_number text NOT NULL DEFAULT '';

UPDATE users SET payment_bank = first.bank, payment_number = first.number
FROM (SELECT DISTINCT ON (user_id) user_id, bank, number FROM payment_details ORDER BY user_id, id) AS first
WHERE users.telegram_id = first.user_id;

DROP TABLE payment_details;
