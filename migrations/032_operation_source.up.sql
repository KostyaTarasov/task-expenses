ALTER TABLE expenses ADD COLUMN source jsonb;
ALTER TABLE incomes ADD COLUMN source jsonb;

WITH parsed AS (
    SELECT id, amount, spent_at, regexp_match(comment, '(?:^|[ (])([0-9]+\.[0-9]{2}) ([A-Z]{3}) по курсу ЦБ ([0-9.]+)\)?$') AS m
    FROM expenses
), valid AS (
    SELECT *, CASE WHEN length(m[1]) <= 32 THEN m[1]::numeric END AS original,
        CASE WHEN length(m[3]) <= 32 AND m[3] ~ '^[0-9]+(\.[0-9]+)?$' THEN m[3]::numeric END AS rate
    FROM parsed WHERE m IS NOT NULL
)
UPDATE expenses e SET source = jsonb_build_object('amount', v.original, 'currency', (v.m)[2], 'rate', v.rate, 'date', v.spent_at)
FROM valid v WHERE e.id=v.id AND v.original BETWEEN 0.01 AND 92233720368547758.07 AND v.rate BETWEEN 0.00000001 AND 92233720368.54775807
    AND abs(round(v.original * v.rate * 100) - v.amount) <= 1;

WITH parsed AS (
    SELECT id, amount, received_at, regexp_match(comment, '(?:^|[ (])([0-9]+\.[0-9]{2}) ([A-Z]{3}) по курсу ЦБ ([0-9.]+)\)?$') AS m
    FROM incomes
), valid AS (
    SELECT *, CASE WHEN length(m[1]) <= 32 THEN m[1]::numeric END AS original,
        CASE WHEN length(m[3]) <= 32 AND m[3] ~ '^[0-9]+(\.[0-9]+)?$' THEN m[3]::numeric END AS rate
    FROM parsed WHERE m IS NOT NULL
)
UPDATE incomes e SET source = jsonb_build_object('amount', v.original, 'currency', (v.m)[2], 'rate', v.rate, 'date', v.received_at)
FROM valid v WHERE e.id=v.id AND v.original BETWEEN 0.01 AND 92233720368547758.07 AND v.rate BETWEEN 0.00000001 AND 92233720368.54775807
    AND abs(round(v.original * v.rate * 100) - v.amount) <= 1;
