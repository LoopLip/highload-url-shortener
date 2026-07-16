package worker

import (
	"context"

	"github.com/LoopLip/highload-url-shortener/internal/repository/cache"
)

// CacheClickProcessor implements ClickProcessor by delegating to a LinkCache.
type CacheClickProcessor struct {
	cache cache.LinkCache
}

// NewCacheClickProcessor creates a new CacheClickProcessor.
func NewCacheClickProcessor(cache cache.LinkCache) *CacheClickProcessor {
	return &CacheClickProcessor{cache: cache}
}

// ProcessClick increments click stats in the cache (Redis).
func (p *CacheClickProcessor) ProcessClick(ctx context.Context, shortCode, clientIP string) error {
	return p.cache.IncrementStats(ctx, shortCode, clientIP)
}
