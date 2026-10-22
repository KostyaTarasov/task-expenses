DROP INDEX debt_payment_settlement_debt_idx;
ALTER TABLE debts DROP COLUMN settlement_id;
ALTER TABLE debt_payments DROP COLUMN settlement_id;
DROP TABLE debt_settlement_items;
DROP INDEX debt_settlement_parties_idx;
DROP INDEX debt_settlement_pending_pair_idx;
DROP TABLE debt_settlement_requests;
