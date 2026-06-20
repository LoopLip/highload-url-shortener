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

	// Connecting to Postgres
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, cfg.PostgresDSN)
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
	defer rdb.Close()

	// Initialization layers
	idGen := idgen.NewIDGenerator(1)
	linkRepo := postgres.NewLinkRepository(pool)
	statsRepo := postgres.NewStatsRepository(pool)

	var linkCache cache.LinkCache = rediscache.NewLinkCache(rdb)

	linkUseCase := usecase.NewLinkUseCase(linkRepo, statsRepo, linkCache, idGen)

	handler := httpDelivery.NewHandler(linkUseCase)
	router := httpDelivery.NewRouter(handler)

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

	if err := srv.Shutdown(ctxShutdown); err != nil {
		slog.Error("server forced to shutdown", "error", err)
		os.Exit(1)
	}

	slog.Info("server stopped gracefully")
}
