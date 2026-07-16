package usecase

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/LoopLip/highload-url-shortener/internal/domain"
	"github.com/LoopLip/highload-url-shortener/internal/pkg/idgen"
	"github.com/LoopLip/highload-url-shortener/internal/repository"
	"github.com/LoopLip/highload-url-shortener/internal/repository/cache"
	"github.com/LoopLip/highload-url-shortener/internal/worker"
	"golang.org/x/sync/singleflight"
)

// LinkUseCase implements business logic for URL shortening and analytics.
type LinkUseCase struct {
	repo      repository.LinkRepository
	statsRepo repository.StatsRepository
	cache     cache.LinkCache
	idgen     *idgen.IDGenerator
	sf        singleflight.Group
	clickPool *worker.ClickWorkerPool
}

// NewLinkUseCase creates a new use case instance.
func NewLinkUseCase(repo repository.LinkRepository, statsRepo repository.StatsRepository, cache cache.LinkCache, idgen *idgen.IDGenerator, clickPool *worker.ClickWorkerPool) *LinkUseCase {
	return &LinkUseCase{
		repo:      repo,
		statsRepo: statsRepo,
		cache:     cache,
		idgen:     idgen,
		clickPool: clickPool,
	}
}

// Create creates a new short link. If URL already exists, returns existing link.
// Uses atomic INSERT ... ON CONFLICT to prevent race conditions on concurrent creation.
func (uc *LinkUseCase) Create(ctx context.Context, originalURL string) (*domain.Link, error) {
	id, shortCode, err := uc.idgen.Generate()
	if err != nil {
		return nil, err
	}

	link := &domain.Link{
		ID:          id,
		ShortCode:   shortCode,
		OriginalURL: originalURL,
		CreatedAt:   time.Now().UTC(),
	}

	result, err := uc.repo.CreateOrGet(ctx, link)
	if err != nil {
		return nil, err
	}

	// Populate cache with the result (either newly created or existing)
	if err := uc.cache.SetURL(ctx, result.ShortCode, result.OriginalURL); err != nil {
		slog.Warn("failed to set cache after creation", "short_code", result.ShortCode, "error", err)
	}

	return result, nil
}

// Get retrieves the original URL and asynchronously increments analytics.
// Uses Cache-Aside pattern with singleflight to protect against cache stampede.
func (uc *LinkUseCase) Get(ctx context.Context, shortCode, clientIP string) (string, error) {
	// 1. Fast path: try cache first
	url, err := uc.cache.GetURL(ctx, shortCode)
	if err == nil {
		uc.asyncIncrementStats(shortCode, clientIP)
		return url, nil
	}

	if !errors.Is(err, cache.ErrLinkNotInCache) {
		slog.Error("cache get error", "error", err)
	}

	// 2. Cache miss — use singleflight to deduplicate concurrent requests
	val, err, _ := uc.sf.Do(shortCode, func() (interface{}, error) {
		slog.Info("cache miss, fetching from db", "short_code", shortCode)
		link, err := uc.repo.GetByShortCode(ctx, shortCode)
		if err != nil {
			return "", err
		}

		// Write-through cache: set synchronously to prevent subsequent cache misses
		if err := uc.cache.SetURL(ctx, link.ShortCode, link.OriginalURL); err != nil {
			slog.Error("failed to set cache", "error", err)
		}

		return link.OriginalURL, nil
	})

	if err != nil {
		return "", err
	}

	uc.asyncIncrementStats(shortCode, clientIP)

	return val.(string), nil
}

// asyncIncrementStats records click stats asynchronously via the worker pool.
// This avoids blocking the HTTP redirect and prevents fire-and-forget goroutines.
// If clickPool is nil (e.g., in tests), stats are skipped.
func (uc *LinkUseCase) asyncIncrementStats(shortCode, clientIP string) {
	if uc.clickPool == nil {
		return
	}
	uc.clickPool.Submit(worker.ClickTask{
		ShortCode: shortCode,
		ClientIP:  clientIP,
	})
}

// GetStats returns aggregated statistics for a short link.
func (uc *LinkUseCase) GetStats(ctx context.Context, shortCode string) (*domain.Stats, error) {
	stats, err := uc.statsRepo.GetStatsByShortCode(ctx, shortCode)
	if err != nil {
		return nil, err
	}
	return stats, nil
}
