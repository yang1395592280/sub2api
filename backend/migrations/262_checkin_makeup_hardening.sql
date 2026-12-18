-- Harden check-in makeup cards:
-- 1. Guarantee each makeup card can be bound to at most one checkin_records row.
-- 2. Speed up per-user monthly makeup quota checks.

CREATE UNIQUE INDEX IF NOT EXISTS idx_checkin_records_makeup_card_id
    ON checkin_records(makeup_card_id)
    WHERE makeup_card_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_checkin_records_user_makeup_date
    ON checkin_records(user_id, checkin_date)
    WHERE is_makeup = TRUE;
