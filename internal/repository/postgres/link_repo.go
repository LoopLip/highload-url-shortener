package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/LoopLip/highload-url-shortener/internal/domain"
	"github.com/LoopLip/highload-url-shortener/internal/repository"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type LinkRepository struct {
	db *pgxpool.Pool
}

func NewLinkRepository(db *pgxpool.Pool) *LinkRepository {
	return &LinkRepository{db: db}
}

// Method inserts new link
func (r *LinkRepository) Create(ctx context.Context, link *domain.Link) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	query := `INSERT INTO links (id, short_code, original_url, created_at) VALUES ($1, $2, $3, $4)`
	_, err := r.db.Exec(ctx, query, link.ID, link.ShortCode, link.OriginalURL, link.CreatedAt)
	if err != nil {
		return fmt.Errorf("failed to insert link: %w", err)
	}
	return nil
}

// Method for searching links on short code
func (r *LinkRepository) GetByShortCode(ctx context.Context, shortCode string) (*domain.Link, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	query := `SELECT id, short_code, original_url, created_at FROM links WHERE short_code = $1`

	var link domain.Link
	err := r.db.QueryRow(ctx, query, shortCode).Scan(&link.ID, &link.ShortCode, &link.OriginalURL, &link.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, repository.ErrLinkNotFound
		}
		return nil, fmt.Errorf("failed to get link by short code: %w", err)
	}
	return &link, nil
}

// Method for searching links on original url
func (r *LinkRepository) GetByOriginalURL(ctx context.Context, originalURL string) (*domain.Link, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	query := `SELECT id, short_code, original_url, created_at FROM links WHERE original_url = $1`

	var link domain.Link
	err := r.db.QueryRow(ctx, query, originalURL).Scan(&link.ID, &link.ShortCode, &link.OriginalURL, &link.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, repository.ErrLinkNotFound
		}
		return nil, fmt.Errorf("failed to get link by original url: %w", err)
	}
	return &link, nil
}
