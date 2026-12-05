-- Loomex Agent Public Community Plugin Marketplace (archive & git dual-mode + reports + admin moderation)
CREATE TABLE IF NOT EXISTS loomex_community_plugins (
    id BIGSERIAL PRIMARY KEY,
    slug VARCHAR(64) NOT NULL,
    author_user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    author_name VARCHAR(128) NOT NULL DEFAULT '',
    name VARCHAR(128) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    category VARCHAR(48) NOT NULL DEFAULT 'general',
    tier VARCHAR(16) NOT NULL DEFAULT 'L1',
    source_kind VARCHAR(16) NOT NULL DEFAULT 'archive',
    git_url TEXT NOT NULL DEFAULT '',
    git_ref VARCHAR(128) NOT NULL DEFAULT '',
    git_subpath VARCHAR(255) NOT NULL DEFAULT '',
    latest_version VARCHAR(48) NOT NULL DEFAULT '1.0.0',
    archive_format VARCHAR(16) NOT NULL DEFAULT 'tar.gz',
    archive_path TEXT NOT NULL DEFAULT '',
    archive_sha256 CHAR(64) NOT NULL DEFAULT '',
    archive_size_bytes BIGINT NOT NULL DEFAULT 0,
    file_count INTEGER NOT NULL DEFAULT 0,
    manifest_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    permissions JSONB NOT NULL DEFAULT '[]'::jsonb,
    tags JSONB NOT NULL DEFAULT '[]'::jsonb,
    has_executable_code BOOLEAN NOT NULL DEFAULT FALSE,
    has_service BOOLEAN NOT NULL DEFAULT FALSE,
    has_panel BOOLEAN NOT NULL DEFAULT FALSE,
    status VARCHAR(24) NOT NULL DEFAULT 'published',
    ban_reason TEXT NOT NULL DEFAULT '',
    downloads_count BIGINT NOT NULL DEFAULT 0,
    report_count INTEGER NOT NULL DEFAULT 0,
    featured BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_loomex_community_plugins_slug
    ON loomex_community_plugins(slug);

CREATE INDEX IF NOT EXISTS idx_loomex_community_plugins_status_downloads
    ON loomex_community_plugins(status, featured DESC, downloads_count DESC, updated_at DESC);

CREATE INDEX IF NOT EXISTS idx_loomex_community_plugins_author
    ON loomex_community_plugins(author_user_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS loomex_community_plugin_reports (
    id BIGSERIAL PRIMARY KEY,
    plugin_id BIGINT NOT NULL REFERENCES loomex_community_plugins(id) ON DELETE CASCADE,
    reporter_user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    reason TEXT NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'open',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_loomex_community_plugin_reports_plugin
    ON loomex_community_plugin_reports(plugin_id, created_at DESC);
