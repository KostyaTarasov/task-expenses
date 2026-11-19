UPDATE users
SET input_currency_pending = FALSE
WHERE coalesce(input_currency, '') = '' AND input_currency_pending;
