package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/LoopLip/highload-url-shortener/internal/domain"
	"github.com/LoopLip/highload-url-shortener/internal/pkg/idgen"
	"github.com/LoopLip/highload-url-shortener/internal/repository"
)

// StatsRepository handles persistent storage of click statistics.
type StatsRepository struct {
	db *pgxpool.Pool
}

// NewStatsRepository creates a new StatsRepository.
func NewStatsRepository(db *pgxpool.Pool) *StatsRepository {
	return &StatsRepository{db: db}
}

// UpdateStatsBatch performs a batch upsert of daily statistics using pgx.Batch.
// Uses a single transaction with a prepared batch to minimize round trips.
func (r *StatsRepository) UpdateStatsBatch(ctx context.Context, stats []domain.Stats) error {
	if len(stats) == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	batch := &pgx.Batch{}

	query := `INSERT INTO link_stats_daily (link_id, stat_date, total_clicks, unique_visitors)
	VALUES ($1, CURRENT_DATE, $2, $3)
	ON CONFLICT (link_id, stat_date)
	DO UPDATE SET
	total_clicks = link_stats_daily.total_clicks + EXCLUDED.total_clicks,
	unique_visitors = link_stats_daily.unique_visitors + EXCLUDED.unique_visitors`

	for _, s := range stats {
		linkID, err := idgen.DecodeBase62(s.ShortCode)
		if err != nil {
			slog.Warn("failed to decode short code", "short_code", s.ShortCode, "error", err)
			continue
		}
		batch.Queue(query, linkID, s.TotalClicks, s.UniqueClicks)
	}

	if batch.Len() == 0 {
		return nil
	}

	// SendBatch executes all queued queries in a single round trip.
	br := r.db.SendBatch(ctx, batch)
	defer func() { _ = br.Close() }()

	for range batch.Len() {
		_, err := br.Exec()
		if err != nil {
			return fmt.Errorf("failed to execute batch statement: %w", err)
		}
	}

	return nil
}

// GetStatsByShortCode returns aggregated statistics for a given short code.
func (r *StatsRepository) GetStatsByShortCode(ctx context.Context, shortCode string) (*domain.Stats, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	query := `SELECT l.short_code,
	COALESCE(SUM(s.total_clicks), 0) as total_clicks,
	COALESCE(SUM(s.unique_visitors), 0) as unique_clicks,
	COALESCE(MAX(s.stat_date), CURRENT_DATE) as last_updated
	FROM links l
	LEFT JOIN link_stats_daily s ON l.id = s.link_id
	WHERE l.short_code = $1
	GROUP BY l.short_code`

	var stats domain.Stats
	err := r.db.QueryRow(ctx, query, shortCode).Scan(
		&stats.ShortCode,
		&stats.TotalClicks,
		&stats.UniqueClicks,
		&stats.LastUpdated,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, repository.ErrLinkNotFound
		}
		return nil, fmt.Errorf("failed to get stats: %w", err)
	}

	return &stats, nil
}
