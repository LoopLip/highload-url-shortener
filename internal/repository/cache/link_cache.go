package cache

import (
	"context"
	"errors"

	"github.com/LoopLip/highload-url-shortener/internal/domain"
)

var ErrLinkNotInCache = errors.New("link not found in cache")

type LinkCache interface {
	GetURL(ctx context.Context, shortCode string) (string, error)
	SetURL(ctx context.Context, shortCode, originalURL string) error
	IncrementStats(ctx context.Context, shortCode, clientIP string) error
	GetAllStats(ctx context.Context) ([]domain.Stats, error)
}
