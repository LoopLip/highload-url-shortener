package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/LoopLip/highload-url-shortener/internal/config"
	"github.com/LoopLip/highload-url-shortener/internal/repository/cache"
	"github.com/LoopLip/highload-url-shortener/internal/repository/cache/rediscache"
	"github.com/LoopLip/highload-url-shortener/internal/repository/postgres"
	"github.com/LoopLip/highload-url-shortener/internal/worker"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	_ "go.uber.org/automaxprocs"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	// Logger
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})))

	// Postgres
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, cfg.PostgresDSN)
	if err != nil {
		slog.Error("failed to connect to postgres", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	// Redis
	redisOpts, err := redis.ParseURL(cfg.RedisDSN)
	if err != nil {
		slog.Error("failed to parse redis url", "error", err)
		os.Exit(1)
	}
	rdb := redis.NewClient(redisOpts)
	defer func() { _ = rdb.Close() }()

	// Dependency Injection
	statsRepo := postgres.NewStatsRepository(pool)
	var linkCache cache.LinkCache = rediscache.NewLinkCache(rdb)

	// Starting worker with 1 minute interval
	agg := worker.NewAggregator(statsRepo, linkCache, 1*time.Minute)

	// Graceful Shutdown
	ctxBg, cancelBg := context.WithCancel(context.Background())
	go agg.Run(ctxBg)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	slog.Info("shutting down worker...")
	cancelBg()
	time.Sleep(1 * time.Second)
	slog.Info("worker stopped")
}
