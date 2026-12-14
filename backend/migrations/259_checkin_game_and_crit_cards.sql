-- Check-in task card-flip game & invite crit cards
-- Backward-compatible: existing checkin_records stay game_mode='classic',
-- existing loomex_agent_invite_rewards stay reward_type='welfare'.

CREATE TABLE IF NOT EXISTS checkin_crit_cards (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    source VARCHAR(32) NOT NULL DEFAULT 'agent_invite',
    source_ref VARCHAR(200) NOT NULL DEFAULT '',
    prob_boost NUMERIC(6,2) NOT NULL DEFAULT 25,
    reward_multiplier NUMERIC(6,2) NOT NULL DEFAULT 1.5,
    status VARCHAR(16) NOT NULL DEFAULT 'available' CHECK (status IN ('available','used','expired','revoked')),
    used_checkin_date VARCHAR(10) NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    used_at TIMESTAMPTZ NULL,
    revoked_at TIMESTAMPTZ NULL,
    revoked_by BIGINT NULL REFERENCES users(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_checkin_crit_cards_user_status
    ON checkin_crit_cards(user_id, status, expires_at);

CREATE UNIQUE INDEX IF NOT EXISTS idx_checkin_crit_cards_source_ref
    ON checkin_crit_cards(source, source_ref)
    WHERE source_ref <> '';

ALTER TABLE checkin_records
    ADD COLUMN IF NOT EXISTS game_mode VARCHAR(24) NOT NULL DEFAULT 'classic',
    ADD COLUMN IF NOT EXISTS win_probability NUMERIC(6,2) NOT NULL DEFAULT 100,
    ADD COLUMN IF NOT EXISTS tasks_completed INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS game_outcome VARCHAR(16) NOT NULL DEFAULT 'win',
    ADD COLUMN IF NOT EXISTS selected_slot INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS crit_card_id BIGINT NULL REFERENCES checkin_crit_cards(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS crit_multiplier NUMERIC(6,2) NOT NULL DEFAULT 1.0;

ALTER TABLE loomex_agent_invite_rewards
    ADD COLUMN IF NOT EXISTS reward_type VARCHAR(24) NOT NULL DEFAULT 'welfare',
    ADD COLUMN IF NOT EXISTS crit_card_count INT NOT NULL DEFAULT 0;

ALTER TABLE loomex_agent_invite_rewards
    ALTER COLUMN reward_amount SET DEFAULT 0;
