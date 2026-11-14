ALTER TABLE accounts
  ADD COLUMN savings_target BIGINT,
  ADD CONSTRAINT accounts_savings_target_check CHECK (savings_target IS NULL OR (savings_target > 0 AND NOT archived));

CREATE UNIQUE INDEX accounts_one_savings_goal_idx ON accounts (user_id) WHERE savings_target IS NOT NULL;
