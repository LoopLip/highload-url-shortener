package rediscache

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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

// GetURL возвращает URL из Redis. Если ключа нет, вернет ErrLinkNotInCache
func (c *LinkCache) GetURL(ctx context.Context, shortCode string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()

	key := fmt.Sprintf("link:%s", shortCode)
	url, err := c.rdb.Get(ctx, key).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return "", cache.ErrLinkNotInCache
		}
		// ИСПРАВЛЕНО: здесь было &err, нужно просто err
		return "", fmt.Errorf("redis get url: %w", err)
	}
	return url, nil
}

// SetURL кладет URL в Redis с TTL 24 часа
func (c *LinkCache) SetURL(ctx context.Context, shortCode, originalURL string) error {
	ctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()

	key := fmt.Sprintf("link:%s", shortCode)
	if err := c.rdb.Set(ctx, key, originalURL, 24*time.Hour).Err(); err != nil {
		return fmt.Errorf("redis set url: %w", err)
	}
	return nil
}

// IncrementStats инкрементирует общие и уникальные клики
func (c *LinkCache) IncrementStats(ctx context.Context, shortCode, clientIP string) error {
	ctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()

	totalKey := fmt.Sprintf("stats:%s:total", shortCode)
	uniqueKey := fmt.Sprintf("stats:%s:unique", shortCode)

	// Используем Pipeline для отправки нескольких команд за один сетевой запрос
	pipe := c.rdb.TxPipeline()
	pipe.Incr(ctx, totalKey)
	pipe.PFAdd(ctx, uniqueKey, clientIP)

	_, err := pipe.Exec(ctx)
	if err != nil {
		return fmt.Errorf("redis increment stats: %w", err)
	}
	return nil
}

// GetAllStats collecting statistics
func (c *LinkCache) GetAllStats(ctx context.Context) ([]domain.Stats, error) {
	var stats []domain.Stats
	var cursor uint64

	for {
		var keys []string
		var err error

		// Scanning key with pattern stats:*:total
		keys, cursor, err = c.rdb.Scan(ctx, cursor, "stats:*:total", 50).Result()
		if err != nil {
			return nil, fmt.Errorf("redis scan error: %w", err)
		}

		for _, key := range keys {
			// key format: stats:%s:total
			shortCode := key[6 : len(key)-6]
			if shortCode == "" {
				continue
			}

			totalKey := fmt.Sprintf("stats:%s:total", shortCode)
			uniqueKey := fmt.Sprintf("stats:%s:unique", shortCode)

			pipe := c.rdb.Pipeline()
			totalCmd := pipe.Get(ctx, totalKey)
			uniqueCmd := pipe.PFCount(ctx, uniqueKey)
			_, err := pipe.Exec(ctx)
			if err != nil && !errors.Is(err, redis.Nil) {
				slog.Warn("failed to get stats for key", "key", key, "error", err)
				continue
			}

			total, err := totalCmd.Int64()
			if err != nil {
				slog.Warn("failed to parse total clicks", "key", key, "error", err)
				continue
			}

			unique := uniqueCmd.Val()

			if total > 0 {
				stats = append(stats, domain.Stats{
					ShortCode:    shortCode,
					TotalClicks:  uint64(total),
					UniqueClicks: uint64(unique),
					LastUpdated:  time.Now().UTC(),
				})
			}
		}
		if cursor == 0 {
			break
		}
	}
	return stats, nil
}
