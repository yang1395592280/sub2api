-- Check-in 4-card reveal board, streak milestones, and makeup cards
-- Backward-compatible: existing checkin_records keep revealed_cards=NULL, is_makeup=FALSE, streak_days=0.

CREATE TABLE IF NOT EXISTS checkin_makeup_cards (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    source VARCHAR(32) NOT NULL DEFAULT 'agent_invite',
    source_ref VARCHAR(200) NOT NULL DEFAULT '',
    status VARCHAR(16) NOT NULL DEFAULT 'available' CHECK (status IN ('available','used','expired','revoked')),
    used_checkin_date VARCHAR(10) NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    used_at TIMESTAMPTZ NULL,
    revoked_at TIMESTAMPTZ NULL,
    revoked_by BIGINT NULL REFERENCES users(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_checkin_makeup_cards_user_status
    ON checkin_makeup_cards(user_id, status, expires_at);

CREATE UNIQUE INDEX IF NOT EXISTS idx_checkin_makeup_cards_source_ref
    ON checkin_makeup_cards(source, source_ref)
    WHERE source_ref <> '';

ALTER TABLE checkin_records
    ADD COLUMN IF NOT EXISTS revealed_cards JSONB NULL,
    ADD COLUMN IF NOT EXISTS is_makeup BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS streak_days INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS streak_double_applied BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS makeup_card_id BIGINT NULL REFERENCES checkin_makeup_cards(id) ON DELETE SET NULL;

ALTER TABLE loomex_agent_invite_rewards
    ADD COLUMN IF NOT EXISTS makeup_card_count INT NOT NULL DEFAULT 0;
