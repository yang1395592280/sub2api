-- Lucky Upgrade Prize Wheel & Same-Day Invite Bonus Spins
-- Backward-compatible: preserves checkin_records(user_id, checkin_date) uniqueness while recording
-- individual daily_base + invite_bonus wheel spins in checkin_wheel_spins.

CREATE TABLE IF NOT EXISTS checkin_wheel_spins (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    checkin_date VARCHAR(10) NOT NULL,
    spin_index INT NOT NULL DEFAULT 1,
    source VARCHAR(32) NOT NULL DEFAULT 'daily_base' CHECK (source IN ('daily_base', 'invite_bonus')),
    slot_index INT NOT NULL DEFAULT 0,
    slot_label VARCHAR(64) NOT NULL DEFAULT '',
    prize_type VARCHAR(24) NOT NULL DEFAULT 'amount' CHECK (prize_type IN ('amount', 'double_crit', 'makeup_card')),
    reward_amount NUMERIC(20, 8) NOT NULL DEFAULT 0,
    multiplier NUMERIC(10, 2) NOT NULL DEFAULT 1.0,
    upgrade_level INT NOT NULL DEFAULT 0,
    crit_card_id BIGINT NULL REFERENCES checkin_crit_cards(id) ON DELETE SET NULL,
    streak_double_applied BOOLEAN NOT NULL DEFAULT FALSE,
    makeup_card_granted BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, checkin_date, spin_index)
);

CREATE INDEX IF NOT EXISTS idx_checkin_wheel_spins_user_date
    ON checkin_wheel_spins(user_id, checkin_date, spin_index);
