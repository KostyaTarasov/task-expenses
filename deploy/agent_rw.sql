-- Роль для служебного SQL (/api/admin/sql): чтение и правка данных, но без изменения структуры таблиц,
-- без TRUNCATE и без доступа к токенам входа. Выполнить от владельца базы, пароль — тот же, что в
-- ADMIN_DATABASE_URL (повторный запуск меняет пароль и права, данные не трогает):
--   docker compose exec -T db psql -U expenses -d expenses -v password="$AGENT_RW_PASSWORD" < deploy/agent_rw.sql
DO $$
BEGIN
	IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'agent_rw') THEN
		CREATE ROLE agent_rw LOGIN;
	END IF;
END
$$;
GRANT CONNECT ON DATABASE expenses TO agent_rw;
GRANT USAGE ON SCHEMA public TO agent_rw;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO agent_rw;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO agent_rw;
DO $$
DECLARE
	hidden text;
BEGIN
	FOREACH hidden IN ARRAY ARRAY['auth_tokens', 'schema_migrations', 'telegram_inbox', 'telegram_poll_state', 'assistant_effects', 'transfer_requests'] LOOP
		IF to_regclass('public.' || hidden) IS NOT NULL THEN
			EXECUTE format('REVOKE ALL ON %I FROM agent_rw', hidden);
		END IF;
	END LOOP;
END
$$;
-- Таблицы из будущих миграций тоже будут доступны.
ALTER DEFAULT PRIVILEGES FOR ROLE expenses IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO agent_rw;
ALTER DEFAULT PRIVILEGES FOR ROLE expenses IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO agent_rw;
ALTER ROLE agent_rw PASSWORD :'password';
ALTER ROLE agent_rw SET statement_timeout = '15s';
ALTER ROLE agent_rw SET lock_timeout = '5s';
