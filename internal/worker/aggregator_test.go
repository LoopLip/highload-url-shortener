package worker

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/LoopLip/highload-url-shortener/internal/domain"
	"github.com/LoopLip/highload-url-shortener/internal/pkg/idgen"
	"github.com/LoopLip/highload-url-shortener/internal/repository/cache/rediscache"
	"github.com/LoopLip/highload-url-shortener/internal/repository/postgres"
)

// getRedisClient returns a Redis client for testing, or nil if Redis is unavailable.
func getRedisClient() *redis.Client {
	dsn := os.Getenv("REDIS_DSN")
	if dsn == "" {
		dsn = "redis://localhost:6379/0"
	}
	opts, err := redis.ParseURL(dsn)
	if err != nil {
		return nil
	}
	rdb := redis.NewClient(opts)
	// Quick connectivity check.
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		_ = rdb.Close()
		return nil
	}
	return rdb
}

// getPostgresPool returns a pgxpool for testing, or nil if Postgres is unavailable.
func getPostgresPool() *pgxpool.Pool {
	dsn := os.Getenv("POSTGRES_DSN")
	if dsn == "" {
		dsn = "postgres://shortener:shortener_secret@localhost:5432/shortener_db?sslmode=disable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil
	}
	// Quick connectivity check.
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil
	}
	return pool
}

// Sequence:
//  1. Seed click stats in Redis (total + HLL unique).
//  2. Run GetAllStats (uses GETDEL — atomically reads and deletes total key).
//  3. Run UpdateStatsBatch (batch upsert into Postgres).
//  4. Run GetAllStats again — should return empty (keys already deleted).
//  5. Verify link_stats_daily has exactly 1 row, not 2.

// TestAggregatorNoDuplicateStats proves that running the aggregation cycle
// multiple times does NOT produce duplicate rows in link_stats_daily.
func TestAggregatorNoDuplicateStats(t *testing.T) {
	rdb := getRedisClient()
	if rdb == nil {
		t.Skip("Redis is not available, skipping integration test")
	}
	defer func() { _ = rdb.Close() }()

	pool := getPostgresPool()
	if pool == nil {
		t.Skip("PostgreSQL is not available, skipping integration test")
	}
	defer pool.Close()

	ctx := context.Background()

	// =====================================================================
	// 1. DB SCHEMA INITIALIZATION FOR THE TEST
	// =====================================================================
	setupTestDB := `
		CREATE TABLE IF NOT EXISTS links (
			id BIGINT PRIMARY KEY,
			short_code VARCHAR(255) NOT NULL,
			original_url TEXT NOT NULL,
			created_at TIMESTAMP WITH TIME ZONE NOT NULL
		);
		CREATE UNIQUE INDEX IF NOT EXISTS idx_links_original_url ON links(original_url);
		
		CREATE TABLE IF NOT EXISTS link_stats_daily (
			link_id BIGINT REFERENCES links(id) ON DELETE CASCADE,
			stat_date DATE NOT NULL,
			total_clicks BIGINT NOT NULL DEFAULT 0,
			unique_visitors BIGINT NOT NULL DEFAULT 0,
			PRIMARY KEY (link_id, stat_date)
		);
	`
	if _, err := pool.Exec(ctx, setupTestDB); err != nil {
		t.Fatalf("failed to setup test database schema: %v", err)
	}

	// =====================================================================
	// 2. TEST DATA CREATION
	// Use a unique original URL to guarantee no conflicts with previous
	// interrupted test runs, regardless of the generated ID.
	// =====================================================================
	gen := idgen.NewIDGenerator(42)
	id, shortCode, err := gen.Generate()
	if err != nil {
		t.Fatalf("failed to generate id: %v", err)
	}

	uniqueSuffix := fmt.Sprintf("%d", time.Now().UnixNano())
	testOriginalURL := fmt.Sprintf("https://example.com/test-duplicate-%s", uniqueSuffix)
	redisTotalKey := fmt.Sprintf("stats:%s:total", shortCode)
	redisUniqueKey := fmt.Sprintf("stats:%s:unique", shortCode)

	// Pre-test cleanup (best effort, ignores errors if records don't exist)
	_ = rdb.Del(ctx, redisTotalKey, redisUniqueKey)
	_, _ = pool.Exec(ctx, `DELETE FROM link_stats_daily WHERE link_id = (SELECT id FROM links WHERE original_url = $1)`, testOriginalURL)
	_, _ = pool.Exec(ctx, `DELETE FROM links WHERE original_url = $1`, testOriginalURL)

	linkRepo := postgres.NewLinkRepository(pool)
	testLink := &domain.Link{
		ID:          id,
		ShortCode:   shortCode,
		OriginalURL: testOriginalURL,
		CreatedAt:   time.Now().UTC(),
	}
	if err := linkRepo.Create(ctx, testLink); err != nil {
		t.Fatalf("failed to create test link: %v", err)
	}

	linkCache := rediscache.NewLinkCache(rdb)
	statsRepo := postgres.NewStatsRepository(pool)

	// =====================================================================
	// 3. POST-TEST CLEANUP
	// =====================================================================
	t.Cleanup(func() {
		if _, err := pool.Exec(ctx, `DELETE FROM link_stats_daily WHERE link_id = (SELECT id FROM links WHERE original_url = $1)`, testOriginalURL); err != nil {
			t.Logf("cleanup warning: delete link_stats_daily: %v", err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM links WHERE original_url = $1`, testOriginalURL); err != nil {
			t.Logf("cleanup warning: delete links: %v", err)
		}
		_ = rdb.Del(ctx, redisTotalKey, redisUniqueKey)
	})

	// ---- Seed Redis stats ----
	// Simulate 10 clicks from 5 unique IPs.
	for i := 0; i < 10; i++ {
		ip := fmt.Sprintf("192.168.1.%d", i%5)
		err := linkCache.IncrementStats(ctx, shortCode, ip)
		if err != nil {
			t.Fatalf("failed to increment stats: %v", err)
		}
	}

	// ---- First aggregation cycle ----
	stats1, err := linkCache.GetAllStats(ctx)
	if err != nil {
		t.Fatalf("first GetAllStats failed: %v", err)
	}
	if len(stats1) != 1 {
		t.Fatalf("expected 1 stat entry, got %d", len(stats1))
	}
	if stats1[0].TotalClicks != 10 || stats1[0].UniqueClicks != 5 {
		t.Fatalf("expected 10 total / 5 unique, got %d / %d",
			stats1[0].TotalClicks, stats1[0].UniqueClicks)
	}

	if err := statsRepo.UpdateStatsBatch(ctx, stats1); err != nil {
		t.Fatalf("first UpdateStatsBatch failed: %v", err)
	}

	// ---- Second aggregation cycle (should be empty — keys were deleted) ----
	stats2, err := linkCache.GetAllStats(ctx)
	if err != nil {
		t.Fatalf("second GetAllStats failed: %v", err)
	}
	if len(stats2) != 0 {
		t.Fatalf("expected 0 stats on second call (keys consumed), got %d", len(stats2))
	}

	// ---- Verify no duplicates in PostgreSQL ----
	var count int
	err = pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM link_stats_daily WHERE link_id = $1`, id,
	).Scan(&count)
	if err != nil {
		t.Fatalf("failed to count stats rows: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 row in link_stats_daily, got %d — duplication detected!", count)
	}

	// ---- Verify the aggregated values are correct ----
	var total int64
	var unique int64
	err = pool.QueryRow(ctx,
		`SELECT total_clicks, unique_visitors FROM link_stats_daily WHERE link_id = $1`, id,
	).Scan(&total, &unique)
	if err != nil {
		t.Fatalf("failed to read stats from db: %v", err)
	}
	if total != 10 || unique != 5 {
		t.Fatalf("expected 10 total / 5 unique in db, got %d / %d", total, unique)
	}
}
