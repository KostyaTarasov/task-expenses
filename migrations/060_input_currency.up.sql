ALTER TABLE users ADD COLUMN input_currency TEXT NOT NULL DEFAULT '' CHECK (input_currency = '' OR input_currency ~ '^[A-Z]{3}$');
