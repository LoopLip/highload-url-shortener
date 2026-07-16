package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/LoopLip/highload-url-shortener/internal/config"
	httpDelivery "github.com/LoopLip/highload-url-shortener/internal/delivery/http"
	"github.com/LoopLip/highload-url-shortener/internal/pkg/idgen"
	"github.com/LoopLip/highload-url-shortener/internal/repository/cache"
	rediscache "github.com/LoopLip/highload-url-shortener/internal/repository/cache/rediscache"
	"github.com/LoopLip/highload-url-shortener/internal/repository/postgres"
	"github.com/LoopLip/highload-url-shortener/internal/usecase"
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

	// Logger initialization
	var logHandler slog.Handler
	opts := &slog.HandlerOptions{Level: slog.LevelDebug}

	if cfg.Env == "prod" {
		logHandler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		logHandler = slog.NewTextHandler(os.Stdout, opts)
	}
	slog.SetDefault(slog.New(logHandler))

	// Connecting to Postgres with configured connection pool
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	poolCfg, err := pgxpool.ParseConfig(cfg.PostgresDSN)
	if err != nil {
		slog.Error("failed to parse postgres config", "error", err)
		os.Exit(1)
	}
	poolCfg.MaxConns = 25
	poolCfg.MinConns = 5
	poolCfg.MaxConnLifetime = 30 * time.Minute
	poolCfg.MaxConnIdleTime = 5 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		slog.Error("failed to connect to postgres", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	// Connecting to Redis
	redisOpts, err := redis.ParseURL(cfg.RedisDSN)
	if err != nil {
		slog.Error("failed to parse redis url", "error", err)
		os.Exit(1)
	}
	rdb := redis.NewClient(redisOpts)
	defer func() { _ = rdb.Close() }()

	// Initialization layers
	idGen := idgen.NewIDGenerator(1)
	linkRepo := postgres.NewLinkRepository(pool)
	statsRepo := postgres.NewStatsRepository(pool)

	var linkCache cache.LinkCache = rediscache.NewLinkCache(rdb)

	// Click worker pool: 4 workers, 1024 buffered tasks
	clickProc := worker.NewCacheClickProcessor(linkCache)
	clickPool := worker.NewClickWorkerPool(4, 1024, clickProc)
	clickPool.Start(context.Background())

	linkUseCase := usecase.NewLinkUseCase(linkRepo, statsRepo, linkCache, idGen, clickPool)

	handler := httpDelivery.NewHandler(linkUseCase)
	router, rateLimiter := httpDelivery.NewRouter(handler)

	srv := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.HTTP.Port),
		Handler:      router,
		ReadTimeout:  time.Duration(cfg.HTTP.ReadTimeoutSec) * time.Second,
		WriteTimeout: time.Duration(cfg.HTTP.WriteTimeoutSec) * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Starting server
	go func() {
		slog.Info("http server is listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("http server listen error", "error", err)
			os.Exit(1)
		}
	}()

	// Graceful Shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	sig := <-quit
	slog.Info("received shutdown signal, shutting down gracefully...", "signal", sig.String())

	ctxShutdown, cancelShutdown := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelShutdown()

	// 1. Stop HTTP server — no new requests, active handlers finish.
	if err := srv.Shutdown(ctxShutdown); err != nil {
		slog.Error("HTTP server Shutdown error", "error", err)
	}

	// 2. All handlers completed, nobody calls Submit() anymore. Safe to close channel.
	clickPool.Stop()

	// 3. Drain remaining click tasks from the buffer, wait for workers to finish.
	clickPool.WaitForDrain(ctxShutdown)

	// 4. Stop rate limiter cleanup goroutine (least critical, no shared resources).
	rateLimiter.Stop()

	slog.Info("server exited properly")
}
