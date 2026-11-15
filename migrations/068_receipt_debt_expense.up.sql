ALTER TABLE debts ADD COLUMN receipt_expense_id BIGINT REFERENCES expenses(id) ON DELETE SET NULL;
CREATE INDEX debts_receipt_expense_idx ON debts (receipt_expense_id) WHERE receipt_expense_id IS NOT NULL;

WITH shares AS (
    SELECT r.user_id AS creditor_id, (member->>'user_id')::bigint AS debtor_id,
           NULLIF((member->>'debt_id')::bigint, 0) AS debt_id,
           NULLIF((member->>'expense_id')::bigint, 0) AS expense_id,
           '🧾 Чек №' || right(r.id, 6) AS marker
    FROM receipt_drafts r
    CROSS JOIN LATERAL jsonb_array_elements(r.collaboration->'members') AS member
), matched AS (
    SELECT d.id, e.id AS expense_id
    FROM shares s
    JOIN debts d ON d.creditor_id=s.creditor_id AND d.debtor_id=s.debtor_id
        AND (d.id=s.debt_id OR s.debt_id IS NULL AND starts_with(d.comment, s.marker || ' '))
    LEFT JOIN LATERAL (
        SELECT id FROM expenses
        WHERE user_id=s.debtor_id AND (id=s.expense_id OR s.expense_id IS NULL
            AND spent_at=d.lent_at AND starts_with(comment, s.marker || ' '))
        ORDER BY id DESC LIMIT 1
    ) e ON TRUE
    WHERE d.status='confirmed' AND NOT d.debtor_paid_for
      AND (e.id IS NOT NULL OR s.expense_id IS NOT NULL
           AND NOT EXISTS (SELECT FROM expenses WHERE id=s.expense_id))
)
UPDATE debts d SET debtor_paid_for=TRUE, receipt_expense_id=m.expense_id
FROM matched m WHERE d.id=m.id;
