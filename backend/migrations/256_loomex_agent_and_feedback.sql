-- Loomex Agent devices (sessions/online foundation & multi-device management)
CREATE TABLE IF NOT EXISTS agent_devices (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_id VARCHAR(128) NOT NULL,
    device_name VARCHAR(128) NOT NULL DEFAULT '',
    os VARCHAR(32) NOT NULL DEFAULT '',
    arch VARCHAR(32) NOT NULL DEFAULT '',
    app_version VARCHAR(32) NOT NULL DEFAULT '',
    last_ip VARCHAR(64) NOT NULL DEFAULT '',
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_devices_user_device ON agent_devices(user_id, device_id);
CREATE INDEX IF NOT EXISTS idx_agent_devices_last_seen ON agent_devices(last_seen_at DESC);

-- User feedback records (shared by Loomex Agent & Web panel)
CREATE TABLE IF NOT EXISTS user_feedbacks (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    source VARCHAR(32) NOT NULL DEFAULT 'loomex-agent',
    category VARCHAR(32) NOT NULL DEFAULT 'suggestion',
    content TEXT NOT NULL,
    app_version VARCHAR(32) NOT NULL DEFAULT '',
    os_info VARCHAR(128) NOT NULL DEFAULT '',
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    admin_reply TEXT NOT NULL DEFAULT '',
    replied_by BIGINT NULL REFERENCES users(id) ON DELETE SET NULL,
    replied_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_user_feedbacks_user_created ON user_feedbacks(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_user_feedbacks_status_created ON user_feedbacks(status, created_at DESC);
