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
	"golang.org/x/sync/singleflight"
)

// LinkUseCase implements business logic for URL shortening and analytics.
type LinkUseCase struct {
	repo      repository.LinkRepository
	statsRepo repository.StatsRepository
	cache     cache.LinkCache
	idgen     *idgen.IDGenerator
	sf        singleflight.Group
}

// NewLinkUseCase creates a new use case instance.
func NewLinkUseCase(repo repository.LinkRepository, statsRepo repository.StatsRepository, cache cache.LinkCache, idgen *idgen.IDGenerator) *LinkUseCase {
	return &LinkUseCase{
		repo:      repo,
		statsRepo: statsRepo,
		cache:     cache,
		idgen:     idgen,
	}
}

// Create creates a new short link. If URL already exists, returns existing link.
func (uc *LinkUseCase) Create(ctx context.Context, originalURL string) (*domain.Link, error) {
	existingLink, err := uc.repo.GetByOriginalURL(ctx, originalURL)
	if err != nil && !errors.Is(err, repository.ErrLinkNotFound) {
		return nil, err
	}
	if existingLink != nil {
		// Warm up cache with existing link
		if err := uc.cache.SetURL(ctx, existingLink.ShortCode, existingLink.OriginalURL); err != nil {
			slog.Warn("failed to warm up cache", "short_code", existingLink.ShortCode, "error", err)
		}
		return existingLink, nil
	}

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

	if err := uc.repo.Create(ctx, link); err != nil {
		return nil, err
	}

	// Populate cache after creation
	if err := uc.cache.SetURL(ctx, link.ShortCode, link.OriginalURL); err != nil {
		slog.Warn("failed to set cache after creation", "short_code", link.ShortCode, "error", err)
	}

	return link, nil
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

// asyncIncrementStats records click stats asynchronously in Redis to avoid blocking the redirect.
func (uc *LinkUseCase) asyncIncrementStats(shortCode, clientIP string) {
	go func() {
		statsCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		if err := uc.cache.IncrementStats(statsCtx, shortCode, clientIP); err != nil {
			slog.Warn("failed to increment stats", "short_code", shortCode, "error", err)
		}
	}()
}

// GetStats returns aggregated statistics for a short link.
func (uc *LinkUseCase) GetStats(ctx context.Context, shortCode string) (*domain.Stats, error) {
	stats, err := uc.statsRepo.GetStatsByShortCode(ctx, shortCode)
	if err != nil {
		return nil, err
	}
	return stats, nil
}
