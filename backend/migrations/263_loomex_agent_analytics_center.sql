-- Loomex Agent Analytics & Operations Center tables (snapshots, security events, distribution & remote sync stats)

-- 1. Periodic online concurrency snapshots (sampled every 5 minutes, 30-day retention)
CREATE TABLE IF NOT EXISTS agent_online_snapshots (
    id BIGSERIAL PRIMARY KEY,
    sampled_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    online_users INTEGER NOT NULL DEFAULT 0,
    online_devices INTEGER NOT NULL DEFAULT 0,
    ws_pc_count INTEGER NOT NULL DEFAULT 0,
    ws_mobile_count INTEGER NOT NULL DEFAULT 0,
    platform_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    version_json JSONB NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX IF NOT EXISTS idx_agent_online_snapshots_sampled_at
    ON agent_online_snapshots(sampled_at DESC);

-- 2. Anti-cheat & forged-client rejection events (async buffered writes)
CREATE TABLE IF NOT EXISTS agent_security_events (
    id BIGSERIAL PRIMARY KEY,
    event_type VARCHAR(48) NOT NULL,
    reason VARCHAR(128) NOT NULL DEFAULT '',
    user_id BIGINT NOT NULL DEFAULT 0,
    device_id VARCHAR(128) NOT NULL DEFAULT '',
    ip VARCHAR(64) NOT NULL DEFAULT '',
    app_version VARCHAR(32) NOT NULL DEFAULT '',
    user_agent VARCHAR(512) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_security_events_created_at
    ON agent_security_events(created_at DESC);

CREATE INDEX IF NOT EXISTS idx_agent_security_events_type_created
    ON agent_security_events(event_type, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_agent_security_events_user_created
    ON agent_security_events(user_id, created_at DESC)
    WHERE user_id > 0;

-- 3. Desktop release & Mobile OTA distribution telemetry
CREATE TABLE IF NOT EXISTS agent_distribution_events (
    id BIGSERIAL PRIMARY KEY,
    kind VARCHAR(32) NOT NULL,
    platform VARCHAR(48) NOT NULL DEFAULT '',
    version VARCHAR(48) NOT NULL DEFAULT '',
    runtime_version VARCHAR(48) NOT NULL DEFAULT '',
    ip VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_distribution_events_created_at
    ON agent_distribution_events(created_at DESC);

CREATE INDEX IF NOT EXISTS idx_agent_distribution_events_kind_created
    ON agent_distribution_events(kind, created_at DESC);

-- 4. Daily aggregated PC x Mobile remote sync usage counters
CREATE TABLE IF NOT EXISTS agent_remote_daily_stats (
    stat_date DATE PRIMARY KEY,
    prompt_cmds BIGINT NOT NULL DEFAULT 0,
    approval_cmds BIGINT NOT NULL DEFAULT 0,
    task_cmds BIGINT NOT NULL DEFAULT 0,
    other_cmds BIGINT NOT NULL DEFAULT 0,
    signal_l1 BIGINT NOT NULL DEFAULT 0,
    signal_l2 BIGINT NOT NULL DEFAULT 0,
    signal_l3 BIGINT NOT NULL DEFAULT 0,
    preview_uploads BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Helpful index on agent_devices(created_at) for new-device & cohort analytics
CREATE INDEX IF NOT EXISTS idx_agent_devices_created_at
    ON agent_devices(created_at DESC);
