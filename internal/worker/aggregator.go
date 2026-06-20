package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/LoopLip/highload-url-shortener/internal/repository"
	"github.com/LoopLip/highload-url-shortener/internal/repository/cache"
)

// Aggregator periodically collects click statistics from Redis and persists them to PostgreSQL.
type Aggregator struct {
	statsRepo repository.StatsRepository
	cache     cache.LinkCache
	interval  time.Duration
}

// NewAggregator creates a new aggregator worker.
func NewAggregator(statsRepo repository.StatsRepository, cache cache.LinkCache, interval time.Duration) *Aggregator {
	return &Aggregator{
		statsRepo: statsRepo,
		cache:     cache,
		interval:  interval,
	}
}

// Run starts the aggregation loop. Blocks until ctx is cancelled.
func (a *Aggregator) Run(ctx context.Context) {
	ticker := time.NewTicker(a.interval)
	defer ticker.Stop()

	slog.Info("aggregator worker started", "interval", a.interval)

	for {
		select {
		case <-ctx.Done():
			slog.Info("aggregator worker stopped gracefully")
			return
		case <-ticker.C:
			a.aggregate(ctx)
		}
	}
}

func (a *Aggregator) aggregate(ctx context.Context) {
	start := time.Now()

	// Use a derived context with timeout for the aggregation operation
	aggCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	stats, err := a.cache.GetAllStats(aggCtx)
	if err != nil {
		slog.Error("failed to get stats from redis", "error", err)
		return
	}

	if len(stats) == 0 {
		return
	}

	slog.Info("fetched stats from redis", "count", len(stats))

	// Batch write to PostgreSQL
	if err := a.statsRepo.UpdateStatsBatch(aggCtx, stats); err != nil {
		slog.Error("failed to update stats in postgres", "error", err)
		return
	}

	slog.Info("stats aggregated successfully",
		"count", len(stats),
		"duration_ms", time.Since(start).Milliseconds(),
	)
}
