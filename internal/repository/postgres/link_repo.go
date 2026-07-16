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

// Create inserts a new link into the database.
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

// CreateOrGet atomically inserts a link or returns the existing one.
// Uses INSERT ... ON CONFLICT to prevent race conditions on concurrent creation.
func (r *LinkRepository) CreateOrGet(ctx context.Context, link *domain.Link) (*domain.Link, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	query := `INSERT INTO links (id, short_code, original_url, created_at)
	VALUES ($1, $2, $3, $4)
	ON CONFLICT (original_url) DO NOTHING
	RETURNING id, short_code, original_url, created_at`

	var result domain.Link
	err := r.db.QueryRow(ctx, query,
		link.ID, link.ShortCode, link.OriginalURL, link.CreatedAt,
	).Scan(&result.ID, &result.ShortCode, &result.OriginalURL, &result.CreatedAt)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// ON CONFLICT DO NOTHING + RETURNING returns no rows when
			// another goroutine inserted first. Fall back to SELECT.
			return r.GetByOriginalURL(ctx, link.OriginalURL)
		}
		return nil, fmt.Errorf("failed to create or get link: %w", err)
	}

	return &result, nil
}

// GetByShortCode retrieves a link by its short code.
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

// GetByOriginalURL retrieves a link by its original URL.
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
