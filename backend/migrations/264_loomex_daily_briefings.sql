-- Loomex Agent Daily AI Briefings (built-in Horizon-style intelligence pipeline)

CREATE TABLE IF NOT EXISTS agent_daily_briefings (
    id BIGSERIAL PRIMARY KEY,
    briefing_date DATE NOT NULL UNIQUE,
    title VARCHAR(255) NOT NULL,
    overview TEXT NOT NULL DEFAULT '',
    content_markdown TEXT NOT NULL DEFAULT '',
    items_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    tags_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    raw_count INTEGER NOT NULL DEFAULT 0,
    selected_count INTEGER NOT NULL DEFAULT 0,
    model_used VARCHAR(128) NOT NULL DEFAULT '',
    prompt_tokens INTEGER NOT NULL DEFAULT 0,
    completion_tokens INTEGER NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'published',
    published_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_daily_briefings_date_desc
    ON agent_daily_briefings(briefing_date DESC);

CREATE INDEX IF NOT EXISTS idx_agent_daily_briefings_status_date
    ON agent_daily_briefings(status, briefing_date DESC);

CREATE TABLE IF NOT EXISTS agent_daily_briefing_reads (
    briefing_id BIGINT NOT NULL REFERENCES agent_daily_briefings(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL,
    read_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (briefing_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_agent_daily_briefing_reads_user
    ON agent_daily_briefing_reads(user_id, read_at DESC);
