CREATE TABLE category_limit_notifications (
  user_id BIGINT NOT NULL REFERENCES users(telegram_id) CHECK (user_id > 0),
  category TEXT NOT NULL,
  month DATE NOT NULL CHECK (extract(day FROM month) = 1),
  sent_level INTEGER NOT NULL CHECK (sent_level IN (80, 100)),
  PRIMARY KEY (user_id, category, month)
);

CREATE TABLE category_limit_events (
  user_id BIGINT NOT NULL REFERENCES users(telegram_id) CHECK (user_id > 0),
  category TEXT NOT NULL,
  month DATE NOT NULL CHECK (extract(day FROM month) = 1),
  revision BIGINT NOT NULL DEFAULT 1,
  available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  claim_token TEXT,
  locked_until TIMESTAMPTZ,
  PRIMARY KEY (user_id, category, month)
);
CREATE INDEX category_limit_events_due ON category_limit_events (available_at);

CREATE FUNCTION queue_category_limit_event(owner_id BIGINT, category_name TEXT, operation_date DATE) RETURNS void
LANGUAGE plpgsql AS $$
BEGIN
  IF owner_id > 0 AND EXISTS (
    SELECT 1 FROM category_limits WHERE user_id=owner_id AND category=category_name AND amount>0
  ) THEN
    INSERT INTO category_limit_events (user_id, category, month)
    VALUES (owner_id, category_name, date_trunc('month', operation_date)::date)
    ON CONFLICT (user_id, category, month) DO UPDATE
      SET revision=category_limit_events.revision+1, available_at=now();
    PERFORM pg_notify('category_limit_events', 'changed');
  END IF;
END
$$;

CREATE FUNCTION expense_category_limit_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    PERFORM queue_category_limit_event(NEW.user_id, NEW.category, NEW.spent_at);
  ELSIF TG_OP = 'DELETE' THEN
    PERFORM queue_category_limit_event(OLD.user_id, OLD.category, OLD.spent_at);
  ELSE
    PERFORM queue_category_limit_event(OLD.user_id, OLD.category, OLD.spent_at);
    IF OLD.user_id IS DISTINCT FROM NEW.user_id OR OLD.category IS DISTINCT FROM NEW.category
      OR date_trunc('month',OLD.spent_at) IS DISTINCT FROM date_trunc('month',NEW.spent_at) THEN
      PERFORM queue_category_limit_event(NEW.user_id, NEW.category, NEW.spent_at);
    END IF;
  END IF;
  RETURN NULL;
END
$$;

CREATE TRIGGER expense_limit_insert AFTER INSERT ON expenses
FOR EACH ROW EXECUTE FUNCTION expense_category_limit_event();
CREATE TRIGGER expense_limit_delete AFTER DELETE ON expenses
FOR EACH ROW EXECUTE FUNCTION expense_category_limit_event();
CREATE TRIGGER expense_limit_update AFTER UPDATE ON expenses
FOR EACH ROW WHEN (OLD.amount IS DISTINCT FROM NEW.amount OR OLD.category IS DISTINCT FROM NEW.category
  OR OLD.spent_at IS DISTINCT FROM NEW.spent_at OR OLD.user_id IS DISTINCT FROM NEW.user_id)
EXECUTE FUNCTION expense_category_limit_event();
