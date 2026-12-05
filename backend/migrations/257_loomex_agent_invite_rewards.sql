-- Loomex Agent first-use invite welfare reward & strict anti-fraud tracking
ALTER TABLE agent_devices
    ADD COLUMN IF NOT EXISTS hardware_hash VARCHAR(128) NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_agent_devices_hardware_hash
    ON agent_devices(hardware_hash)
    WHERE hardware_hash <> '';

CREATE TABLE IF NOT EXISTS loomex_agent_invite_rewards (
    id BIGSERIAL PRIMARY KEY,
    inviter_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    invitee_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    play_date DATE NOT NULL,
    hardware_hash VARCHAR(128) NOT NULL,
    device_id VARCHAR(128) NOT NULL DEFAULT '',
    inviter_ip VARCHAR(64) NOT NULL DEFAULT '',
    invitee_ip VARCHAR(64) NOT NULL DEFAULT '',
    inviter_subnet VARCHAR(64) NOT NULL DEFAULT '',
    invitee_subnet VARCHAR(64) NOT NULL DEFAULT '',
    os VARCHAR(32) NOT NULL DEFAULT '',
    arch VARCHAR(32) NOT NULL DEFAULT '',
    app_version VARCHAR(32) NOT NULL DEFAULT '',
    is_vm BOOLEAN NOT NULL DEFAULT FALSE,
    reward_amount NUMERIC(20,8) NOT NULL DEFAULT 10,
    status VARCHAR(24) NOT NULL,
    risk_reason VARCHAR(255) NOT NULL DEFAULT '',
    operation_id VARCHAR(200) NOT NULL DEFAULT '',
    granted_at TIMESTAMPTZ NULL,
    revoked_at TIMESTAMPTZ NULL,
    revoked_by BIGINT NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Each invitee account can only ever settle one invite reward record (granted / blocked / revoked)
CREATE UNIQUE INDEX IF NOT EXISTS idx_loomex_invite_rewards_invitee
    ON loomex_agent_invite_rewards(invitee_id);

-- Each physical machine (hardware_hash) can only ever grant a reward ONCE globally
CREATE UNIQUE INDEX IF NOT EXISTS idx_loomex_invite_rewards_hw_granted
    ON loomex_agent_invite_rewards(hardware_hash)
    WHERE status = 'granted';

-- Fast lookup for inviter daily cap enforcement (max 3/day) and admin audit views
CREATE INDEX IF NOT EXISTS idx_loomex_invite_rewards_inviter_day
    ON loomex_agent_invite_rewards(inviter_id, play_date, status);

CREATE INDEX IF NOT EXISTS idx_loomex_invite_rewards_ip_created
    ON loomex_agent_invite_rewards(invitee_ip, created_at DESC)
    WHERE invitee_ip <> '';

CREATE INDEX IF NOT EXISTS idx_loomex_invite_rewards_subnet_created
    ON loomex_agent_invite_rewards(invitee_subnet, created_at DESC)
    WHERE invitee_subnet <> '';

CREATE INDEX IF NOT EXISTS idx_loomex_invite_rewards_created
    ON loomex_agent_invite_rewards(created_at DESC);
