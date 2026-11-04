ALTER TABLE deposits ADD COLUMN term_days INT CHECK (term_days IS NULL OR term_days BETWEEN 1 AND 3660);
ALTER TABLE deposits DROP CONSTRAINT deposits_check;
ALTER TABLE deposits ADD CONSTRAINT deposits_term_check CHECK (
  (term_months IS NULL OR term_days IS NULL)
  AND (payout <> 'end' OR term_months IS NOT NULL OR term_days IS NOT NULL)
);
