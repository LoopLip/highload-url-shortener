CREATE TABLE IF NOT EXISTS links (
    id BIGINT PRIMARY KEY,
    short_code VARCHAR(10) UNIQUE NOT NULL,
    original_url TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Index for fast lookup by short_code (redirect path)
CREATE INDEX IF NOT EXISTS idx_links_short_code ON links(short_code);

-- Unique constraint for atomic deduplication via INSERT ... ON CONFLICT
CREATE UNIQUE INDEX IF NOT EXISTS idx_links_original_url ON links(original_url);

CREATE TABLE IF NOT EXISTS link_stats_daily (
    link_id BIGINT NOT NULL REFERENCES links(id) ON DELETE CASCADE,
    stat_date DATE NOT NULL DEFAULT CURRENT_DATE,
    total_clicks BIGINT NOT NULL DEFAULT 0,
    unique_visitors BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (link_id, stat_date)
);

-- Index for fast stats retrieval by link_id
CREATE INDEX IF NOT EXISTS idx_link_stats_daily_link_id ON link_stats_daily(link_id);