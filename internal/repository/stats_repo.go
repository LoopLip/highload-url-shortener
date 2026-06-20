package repository

import (
	"context"

	"github.com/LoopLip/highload-url-shortener/internal/domain"
)

type StatsRepository interface {
	UpdateStatsBatch(ctx context.Context, stats []domain.Stats) error
	GetStatsByShortCode(ctx context.Context, shortCode string) (*domain.Stats, error)
}
