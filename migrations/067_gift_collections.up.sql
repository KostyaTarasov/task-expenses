CREATE TABLE gift_collections (
    token TEXT PRIMARY KEY,
    owner_id BIGINT NOT NULL REFERENCES users(telegram_id) ON DELETE CASCADE,
    message_id INTEGER NOT NULL,
    title TEXT NOT NULL,
    currency TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    closed BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE (owner_id, message_id)
);

CREATE UNIQUE INDEX gift_collections_one_open ON gift_collections (owner_id) WHERE NOT closed;

CREATE TABLE gift_contributions (
    id BIGSERIAL PRIMARY KEY,
    collection_token TEXT NOT NULL REFERENCES gift_collections(token) ON DELETE CASCADE,
    participant_id BIGINT NOT NULL REFERENCES users(telegram_id) ON DELETE CASCADE,
    message_id INTEGER NOT NULL,
    amount BIGINT NOT NULL CHECK (amount > 0 AND amount <= 100000000000),
    received BOOLEAN NOT NULL DEFAULT FALSE,
    cancelled BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE (collection_token, participant_id, message_id)
);

CREATE UNIQUE INDEX gift_contributions_active ON gift_contributions (collection_token, participant_id) WHERE NOT cancelled;
CREATE INDEX gift_contributions_participant ON gift_contributions (participant_id);
