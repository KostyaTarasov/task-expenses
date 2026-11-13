CREATE TABLE product_events (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(telegram_id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('start','first_expense','undo','category_fix')),
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT statement_timestamp(),
    source_tag TEXT CHECK (source_tag IS NULL OR (kind = 'start' AND source_tag ~ '^[a-z0-9][a-z0-9_-]{0,31}$'))
);

CREATE UNIQUE INDEX product_events_first_per_user
    ON product_events (user_id, kind) WHERE kind IN ('start','first_expense');

INSERT INTO product_events (user_id, kind, occurred_at)
SELECT user_id, 'first_expense', min(created_at)
FROM expenses
WHERE transfer_id IS NULL AND category NOT IN ('комиссии переводов','корректировка остатка')
GROUP BY user_id;

CREATE FUNCTION record_expense_product_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.transfer_id IS NOT NULL OR NEW.category IN ('комиссии переводов','корректировка остатка') THEN
        RETURN NEW;
    END IF;
    IF TG_OP = 'INSERT' THEN
        IF NOT EXISTS (SELECT 1 FROM product_events WHERE user_id = NEW.user_id AND kind = 'first_expense') THEN
            INSERT INTO product_events (user_id, kind, occurred_at)
            VALUES (NEW.user_id, 'first_expense', NEW.created_at)
            ON CONFLICT DO NOTHING;
        END IF;
    ELSIF OLD.category IS DISTINCT FROM NEW.category THEN
        INSERT INTO product_events (user_id, kind) VALUES (NEW.user_id, 'category_fix');
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER expense_product_event
    AFTER INSERT OR UPDATE OF category ON expenses
    FOR EACH ROW EXECUTE FUNCTION record_expense_product_event();
