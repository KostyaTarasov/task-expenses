DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM deposits WHERE term_days IS NOT NULL) THEN
    RAISE EXCEPTION 'Cannot remove day-based deposit terms while they are in use';
  END IF;
END $$;
ALTER TABLE deposits DROP CONSTRAINT deposits_term_check;
ALTER TABLE deposits ADD CONSTRAINT deposits_check CHECK (payout <> 'end' OR term_months IS NOT NULL);
ALTER TABLE deposits DROP COLUMN term_days;
