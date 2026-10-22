UPDATE debts SET status='personal' WHERE status='rejected';

ALTER TABLE debts DROP CONSTRAINT debts_status_check;

ALTER TABLE debts
  ADD CONSTRAINT debts_status_check CHECK (status IN ('personal','pending','confirmed'));
