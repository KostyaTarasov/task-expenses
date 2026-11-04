DROP TRIGGER expense_limit_update ON expenses;
DROP TRIGGER expense_limit_delete ON expenses;
DROP TRIGGER expense_limit_insert ON expenses;
DROP FUNCTION expense_category_limit_event();
DROP FUNCTION queue_category_limit_event(BIGINT, TEXT, DATE);
DROP TABLE category_limit_events;
DROP TABLE category_limit_notifications;
