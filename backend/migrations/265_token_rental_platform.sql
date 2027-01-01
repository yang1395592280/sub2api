-- 265_token_rental_platform.sql
-- Loomex Agent 自有账号 Token 交易平台（社区在线算力出租 + 独立收益与冻结账本 + 降智暗桩检测）

-- 1. users 表新增独立出租收益字段（与 balance 充值余额及 checkin/liyu/gift 福利余额物理隔离）
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS rental_balance        NUMERIC(20, 8) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS rental_frozen_balance NUMERIC(20, 8) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS rental_banned         BOOLEAN        NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS rental_buyer_banned   BOOLEAN        NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS rental_cyber_hits     INT            NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_users_rental_balance ON users (rental_balance DESC) WHERE deleted_at IS NULL;

-- 2. 卖方挂牌出租账号表（独立存储，不污染原 accounts 表）
CREATE TABLE IF NOT EXISTS rental_accounts (
    id                    BIGSERIAL      PRIMARY KEY,
    seller_user_id        BIGINT         NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    upstream_account_id   BIGINT         REFERENCES accounts(id) ON DELETE SET NULL,
    device_id             VARCHAR(128)   NOT NULL,
    local_account_id      VARCHAR(128)   NOT NULL,
    account_label         VARCHAR(128)   NOT NULL DEFAULT '',
    platform              VARCHAR(32)    NOT NULL DEFAULT 'openai',
    plan_type             VARCHAR(32)    NOT NULL DEFAULT 'unknown',
    supported_models      JSONB          NOT NULL DEFAULT '[]'::jsonb,
    status                VARCHAR(32)    NOT NULL DEFAULT 'paused', -- active | paused | quota_reached | quality_failed | banned
    total_quota_cap       NUMERIC(20, 8) NOT NULL DEFAULT 0,
    total_quota_used      NUMERIC(20, 8) NOT NULL DEFAULT 0,
    daily_quota_cap       NUMERIC(20, 8) NOT NULL DEFAULT 0,
    daily_quota_used      NUMERIC(20, 8) NOT NULL DEFAULT 0,
    daily_quota_reset_at  TIMESTAMPTZ    NOT NULL DEFAULT NOW(),
    reserve_5h_pct        INT            NOT NULL DEFAULT 25,
    reserve_7d_pct        INT            NOT NULL DEFAULT 15,
    max_concurrency       INT            NOT NULL DEFAULT 1,
    last_5h_remaining_pct DOUBLE PRECISION,
    last_7d_remaining_pct DOUBLE PRECISION,
    quality_status        VARCHAR(32)    NOT NULL DEFAULT 'pending', -- pending | healthy | degraded | failed
    quality_score         INT            NOT NULL DEFAULT 0,
    last_quality_check_at TIMESTAMPTZ,
    last_online_at        TIMESTAMPTZ,
    ban_reason            TEXT           NOT NULL DEFAULT '',
    created_at            TIMESTAMPTZ    NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ    NOT NULL DEFAULT NOW(),
    UNIQUE (seller_user_id, device_id, local_account_id)
);

CREATE INDEX IF NOT EXISTS idx_rental_accounts_seller ON rental_accounts (seller_user_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_rental_accounts_status ON rental_accounts (status, quality_status);

-- 3. 出租收益不可篡改账本表（1~2天冻结期，默认48小时）
CREATE TABLE IF NOT EXISTS rental_earning_ledgers (
    id                    BIGSERIAL      PRIMARY KEY,
    dispatch_id           VARCHAR(64)    NOT NULL UNIQUE,
    usage_log_id          BIGINT,
    seller_user_id        BIGINT         NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    buyer_user_id         BIGINT         NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    rental_account_id     BIGINT         NOT NULL REFERENCES rental_accounts(id) ON DELETE CASCADE,
    model                 VARCHAR(128)   NOT NULL DEFAULT '',
    server_input_tokens   INT            NOT NULL DEFAULT 0,
    server_output_tokens  INT            NOT NULL DEFAULT 0,
    claimed_input_tokens  INT            NOT NULL DEFAULT 0,
    claimed_output_tokens INT            NOT NULL DEFAULT 0,
    buyer_paid_amount     NUMERIC(20, 8) NOT NULL DEFAULT 0,
    platform_fee_rate     NUMERIC(6, 4)  NOT NULL DEFAULT 0.1000,
    platform_fee_amount   NUMERIC(20, 8) NOT NULL DEFAULT 0,
    seller_net_amount     NUMERIC(20, 8) NOT NULL DEFAULT 0,
    status                VARCHAR(24)    NOT NULL DEFAULT 'frozen', -- frozen | settled | forfeited
    unlock_at             TIMESTAMPTZ    NOT NULL,
    settled_at            TIMESTAMPTZ,
    forfeit_reason        TEXT           NOT NULL DEFAULT '',
    created_at            TIMESTAMPTZ    NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_rental_ledgers_unlock ON rental_earning_ledgers (status, unlock_at);
CREATE INDEX IF NOT EXISTS idx_rental_ledgers_seller ON rental_earning_ledgers (seller_user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_rental_ledgers_account ON rental_earning_ledgers (rental_account_id, created_at DESC);

-- 4. 降智与暗桩质量检测记录表
CREATE TABLE IF NOT EXISTS rental_quality_probes (
    id                BIGSERIAL    PRIMARY KEY,
    rental_account_id BIGINT       NOT NULL REFERENCES rental_accounts(id) ON DELETE CASCADE,
    probe_type        VARCHAR(32)  NOT NULL DEFAULT 'scheduled', -- onboarding | scheduled | stealth_canary | manual
    model             VARCHAR(128) NOT NULL DEFAULT '',
    verdict           VARCHAR(24)  NOT NULL DEFAULT 'unknown',   -- pass | degraded | fail | timeout | error
    score             INT          NOT NULL DEFAULT 0,
    reason_code       VARCHAR(64)  NOT NULL DEFAULT '',
    ttft_ms           INT          NOT NULL DEFAULT 0,
    latency_ms        INT          NOT NULL DEFAULT 0,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_rental_probes_account ON rental_quality_probes (rental_account_id, created_at DESC);

-- 5. 风控告警与审计日志表
CREATE TABLE IF NOT EXISTS rental_risk_events (
    id                BIGSERIAL    PRIMARY KEY,
    seller_user_id    BIGINT,
    buyer_user_id     BIGINT,
    rental_account_id BIGINT,
    dispatch_id       VARCHAR(64)  NOT NULL DEFAULT '',
    event_type        VARCHAR(64)  NOT NULL, -- usage_inflation | self_dealing | quality_drop | manual_forfeit | manual_ban
    severity          VARCHAR(16)  NOT NULL DEFAULT 'warn', -- info | warn | critical
    detail            TEXT         NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_rental_risk_events_created ON rental_risk_events (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_rental_risk_events_seller ON rental_risk_events (seller_user_id, created_at DESC);
