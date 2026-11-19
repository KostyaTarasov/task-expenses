UPDATE users
SET input_currency_pending = TRUE
WHERE coalesce(input_currency, '') = '';
