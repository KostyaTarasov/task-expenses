DELETE FROM auth_tokens WHERE kind = 'login_confirmation';
ALTER TABLE auth_tokens DROP CONSTRAINT auth_tokens_kind_check;
ALTER TABLE auth_tokens ADD CONSTRAINT auth_tokens_kind_check
    CHECK (kind IN ('login', 'session'));
