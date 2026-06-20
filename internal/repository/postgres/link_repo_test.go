package postgres

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/LoopLip/highload-url-shortener/internal/domain"
	"github.com/LoopLip/highload-url-shortener/internal/repository"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// setupTestDB поднимает реальный Postgres в Docker и накатывает миграции
func setupTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()

	req := testcontainers.ContainerRequest{
		Image:        "postgres:16-alpine",
		ExposedPorts: []string{"5432/tcp"},
		Env: map[string]string{
			"POSTGRES_USER":     "test",
			"POSTGRES_PASSWORD": "test",
			"POSTGRES_DB":       "test_db",
		},
		WaitingFor: wait.ForLog("database system is ready to accept connections").
			WithOccurrence(2).
			WithStartupTimeout(30 * time.Second),
	}

	postgresContainer, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: req,
		Started:          true,
	})
	require.NoError(t, err)

	// Чистим контейнер после теста
	t.Cleanup(func() {
		require.NoError(t, postgresContainer.Terminate(ctx))
	})

	// Получаем хост и порт для подключения
	host, err := postgresContainer.Host(ctx)
	require.NoError(t, err)
	port, err := postgresContainer.MappedPort(ctx, "5432")
	require.NoError(t, err)

	dsn := fmt.Sprintf("postgres://test:test@%s:%s/test_db?sslmode=disable", host, port.Port())

	// Создаем пул соединений
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)

	// Читаем SQL-файл миграции напрямую (обход проблемы кириллицы в URL для golang-migrate)
	absPath, err := filepath.Abs("../../../migrations/000001_init.up.sql")
	require.NoError(t, err)

	schemaSQL, err := os.ReadFile(absPath)
	require.NoError(t, err)

	// Применяем схему
	_, err = pool.Exec(ctx, string(schemaSQL))
	require.NoError(t, err)

	t.Cleanup(func() {
		pool.Close()
	})

	return pool
}

func TestLinkRepository_CreateAndGet(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	pool := setupTestDB(t)
	repo := NewLinkRepository(pool)
	ctx := context.Background()

	// Подготавливаем тестовую ссылку
	link := &domain.Link{
		ID:          123456789,
		ShortCode:   "aB3xY9",
		OriginalURL: "https://example.com/very/long/path&quot",
		CreatedAt:   time.Now().UTC().Truncate(time.Second),
	}

	// Тест Create
	t.Run("Create Link", func(t *testing.T) {
		err := repo.Create(ctx, link)
		require.NoError(t, err)
	})

	// Тест GetByShortCode
	t.Run("Get By Short Code", func(t *testing.T) {
		found, err := repo.GetByShortCode(ctx, link.ShortCode)
		require.NoError(t, err)
		assert.Equal(t, link.ID, found.ID)
		assert.Equal(t, link.ShortCode, found.ShortCode)
		assert.Equal(t, link.OriginalURL, found.OriginalURL)
		assert.WithinDuration(t, link.CreatedAt, found.CreatedAt, time.Second)
	})

	// Тест GetByOriginalURL
	t.Run("Get By Original URL", func(t *testing.T) {
		found, err := repo.GetByOriginalURL(ctx, link.OriginalURL)
		require.NoError(t, err)
		assert.Equal(t, link.ShortCode, found.ShortCode)
	})

	// Тест на ошибку Not Found
	t.Run("Get Non-Existent Link", func(t *testing.T) {
		_, err := repo.GetByShortCode(ctx, "nonexistent")
		assert.ErrorIs(t, err, repository.ErrLinkNotFound)
	})
}
