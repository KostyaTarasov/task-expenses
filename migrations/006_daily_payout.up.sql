ALTER TABLE deposits DROP CONSTRAINT deposits_payout_check;
ALTER TABLE deposits ADD CONSTRAINT deposits_payout_check CHECK (payout IN ('daily','monthly','quarterly','yearly','end'));
