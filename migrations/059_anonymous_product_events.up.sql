CREATE TABLE anonymous_product_events (
    event_key TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('photo_intent','receipt_expired')),
    choice TEXT NOT NULL DEFAULT '',
    occurred_on DATE NOT NULL,
    PRIMARY KEY (kind, event_key),
    CHECK ((kind = 'receipt_expired' AND choice = '') OR
           (kind = 'photo_intent' AND choice IN ('expense','income','debt','split','investments','inspect','cancel')))
);

CREATE INDEX receipt_drafts_collecting_expiry_idx ON receipt_drafts (expires_at)
    WHERE status = 'draft' AND collaboration->>'state' = 'collecting';
