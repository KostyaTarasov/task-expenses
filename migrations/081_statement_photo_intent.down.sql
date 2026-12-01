DELETE FROM anonymous_product_events WHERE kind = 'photo_intent' AND choice = 'statement';

ALTER TABLE anonymous_product_events
  DROP CONSTRAINT anonymous_product_events_check,
  ADD CONSTRAINT anonymous_product_events_check CHECK (
    (kind = 'receipt_expired' AND choice = '') OR
    (kind = 'photo_intent' AND choice IN ('expense','income','debt','split','investments','inspect','cancel'))
  );
