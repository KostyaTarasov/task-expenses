CREATE TABLE receipt_analytics_events (
 receipt_id TEXT NOT NULL CHECK (receipt_id ~ '^[0-9a-f]{32}$'),
 owner_id BIGINT NOT NULL REFERENCES users(telegram_id) ON DELETE CASCADE,
 user_id BIGINT NOT NULL REFERENCES users(telegram_id) ON DELETE CASCADE,
 kind TEXT NOT NULL CHECK (kind IN ('created','reviewed','published','invite_sent','participant_opened','share_saved','completed')),
 occurred_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY (receipt_id,kind,user_id),
 CHECK ((kind IN ('created','reviewed','published','completed') AND user_id=owner_id)
     OR (kind IN ('invite_sent','participant_opened','share_saved') AND user_id<>owner_id))
);
CREATE INDEX receipt_analytics_actor_idx ON receipt_analytics_events(user_id,kind,occurred_at);

CREATE TABLE receipt_analytics_cohorts (
 user_id BIGINT PRIMARY KEY REFERENCES users(telegram_id) ON DELETE CASCADE,
 source TEXT NOT NULL CHECK (source IN ('personal_invite','external','unknown'))
);

CREATE FUNCTION record_receipt_analytics() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
 member JSONB;
 published BOOLEAN;
BEGIN
 IF TG_OP='INSERT' THEN
  INSERT INTO receipt_analytics_events VALUES (NEW.id,NEW.user_id,NEW.user_id,'created',NEW.created_at)
   ON CONFLICT DO NOTHING;
  RETURN NEW;
 END IF;

 published := COALESCE(NEW.collaboration->>'state','') IN ('collecting','review','committed')
  AND COALESCE(OLD.collaboration->>'state','') NOT IN ('collecting','review','committed');

 IF (NEW.input->>'needs_review'='false' AND OLD.input->>'needs_review'='true')
  OR published OR (NEW.status='committed' AND OLD.status<>'committed') THEN
  INSERT INTO receipt_analytics_events VALUES (NEW.id,NEW.user_id,NEW.user_id,'reviewed',NEW.updated_at)
   ON CONFLICT DO NOTHING;
 END IF;

 IF published THEN
  INSERT INTO receipt_analytics_events VALUES (NEW.id,NEW.user_id,NEW.user_id,'published',NEW.updated_at)
   ON CONFLICT DO NOTHING;
 END IF;

 IF NEW.collaboration->>'mode'<>'equal' THEN
  FOR member IN SELECT value FROM jsonb_array_elements(NEW.collaboration->'members') LOOP
   IF (member->>'user_id')::bigint<>NEW.user_id AND member->>'submitted'='true'
    AND NOT EXISTS (SELECT FROM jsonb_array_elements(OLD.collaboration->'members') old_member
     WHERE old_member->>'user_id'=member->>'user_id' AND old_member->>'submitted'='true') THEN
    INSERT INTO receipt_analytics_events VALUES (NEW.id,NEW.user_id,(member->>'user_id')::bigint,'share_saved',NEW.updated_at)
     ON CONFLICT DO NOTHING;
   END IF;
  END LOOP;
 END IF;

 IF NEW.status='committed' AND OLD.status<>'committed' THEN
  INSERT INTO receipt_analytics_events VALUES (NEW.id,NEW.user_id,NEW.user_id,'completed',NEW.updated_at)
   ON CONFLICT DO NOTHING;
 END IF;
 RETURN NEW;
END
$$;

CREATE TRIGGER receipt_analytics AFTER INSERT OR UPDATE ON receipt_drafts
 FOR EACH ROW EXECUTE FUNCTION record_receipt_analytics();
