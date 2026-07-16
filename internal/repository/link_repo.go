package repository

import (
	"context"
	"errors"

	"github.com/LoopLip/highload-url-shortener/internal/domain"
)

var ErrLinkNotFound = errors.New("link not found")

type LinkRepository interface {
	Create(ctx context.Context, link *domain.Link) error
	CreateOrGet(ctx context.Context, link *domain.Link) (*domain.Link, error)
	GetByShortCode(ctx context.Context, shortCode string) (*domain.Link, error)
	GetByOriginalURL(ctx context.Context, originalURL string) (*domain.Link, error)
}
