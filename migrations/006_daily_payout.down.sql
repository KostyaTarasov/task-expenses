UPDATE deposits SET payout = 'monthly' WHERE payout = 'daily';
ALTER TABLE deposits DROP CONSTRAINT deposits_payout_check;
ALTER TABLE deposits ADD CONSTRAINT deposits_payout_check CHECK (payout IN ('monthly','quarterly','yearly','end'));
