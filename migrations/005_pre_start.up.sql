ALTER TABLE holdings ADD COLUMN pre_start BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE deposits ADD COLUMN pre_start BOOLEAN NOT NULL DEFAULT false;
UPDATE holdings SET pre_start = true WHERE comment LIKE '%дата покупки неизвестна%';
