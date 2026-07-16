package rediscache

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/LoopLip/highload-url-shortener/internal/domain"
	"github.com/LoopLip/highload-url-shortener/internal/repository/cache"
	"github.com/redis/go-redis/v9"
)

type LinkCache struct {
	rdb *redis.Client
}

func NewLinkCache(rdb *redis.Client) *LinkCache {
	return &LinkCache{rdb: rdb}
}

// GetURL returns the URL from Redis. Returns ErrLinkNotInCache if key is missing.
func (c *LinkCache) GetURL(ctx context.Context, shortCode string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()

	key := fmt.Sprintf("link:%s", shortCode)
	url, err := c.rdb.Get(ctx, key).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return "", cache.ErrLinkNotInCache
		}
		return "", fmt.Errorf("redis get url: %w", err)
	}
	return url, nil
}

// SetURL stores the URL in Redis with a 24-hour TTL.
func (c *LinkCache) SetURL(ctx context.Context, shortCode, originalURL string) error {
	ctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()

	key := fmt.Sprintf("link:%s", shortCode)
	if err := c.rdb.Set(ctx, key, originalURL, 24*time.Hour).Err(); err != nil {
		return fmt.Errorf("redis set url: %w", err)
	}
	return nil
}

// IncrementStats increments total clicks and adds the client IP to HyperLogLog for unique counting.
func (c *LinkCache) IncrementStats(ctx context.Context, shortCode, clientIP string) error {
	ctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()

	totalKey := fmt.Sprintf("stats:%s:total", shortCode)
	uniqueKey := fmt.Sprintf("stats:%s:unique", shortCode)

	// Use TxPipeline to batch INCR and PFADD into a single round trip.
	pipe := c.rdb.TxPipeline()
	pipe.Incr(ctx, totalKey)
	pipe.PFAdd(ctx, uniqueKey, clientIP)

	_, err := pipe.Exec(ctx)
	if err != nil {
		return fmt.Errorf("redis increment stats: %w", err)
	}
	return nil
}

// GetAllStats atomically reads and deletes click stats from Redis.
// Uses GETDEL for total clicks to prevent duplicate reads on retry.
func (c *LinkCache) GetAllStats(ctx context.Context) ([]domain.Stats, error) {
	var stats []domain.Stats
	var cursor uint64

	for {
		keys, cursor, err := c.rdb.Scan(ctx, cursor, "stats:*:total", 50).Result()
		if err != nil {
			return nil, fmt.Errorf("redis scan error: %w", err)
		}

		for _, key := range keys {
			// key format: "stats:<shortCode>:total"
			if len(key) < 12 {
				continue
			}
			shortCode := key[6 : len(key)-6]
			if shortCode == "" {
				continue
			}

			totalKey := fmt.Sprintf("stats:%s:total", shortCode)
			uniqueKey := fmt.Sprintf("stats:%s:unique", shortCode)

			// Atomically get and delete total clicks — prevents duplicate aggregation.
			// This provides the same guarantees as GETDEL but is compatible with Redis < 6.2.
			pipe := c.rdb.TxPipeline()
			getCmd := pipe.Get(ctx, totalKey)
			pipe.Del(ctx, totalKey)
			_, pipeErr := pipe.Exec(ctx)

			totalStr, err := getCmd.Result()
			if errors.Is(err, redis.Nil) {
				// Key was already consumed by another aggregator instance.
				continue
			}
			if err != nil {
				slog.Warn("failed to get total clicks", "key", totalKey, "error", err)
				continue
			}
			_ = pipeErr

			total, err := strconv.ParseInt(totalStr, 10, 64)
			if err != nil || total == 0 {
				continue
			}

			// Read unique count via PFCOUNT, then delete the HLL key.
			unique, err := c.rdb.PFCount(ctx, uniqueKey).Result()
			if err != nil {
				slog.Warn("failed to PFCOUNT unique clicks", "key", uniqueKey, "error", err)
			}
			// Best-effort delete of the HLL key.
			_ = c.rdb.Del(ctx, uniqueKey).Err()

			stats = append(stats, domain.Stats{
				ShortCode:    shortCode,
				TotalClicks:  uint64(total),
				UniqueClicks: uint64(unique),
				LastUpdated:  time.Now().UTC(),
			})
		}

		if cursor == 0 {
			break
		}
	}

	return stats, nil
}
