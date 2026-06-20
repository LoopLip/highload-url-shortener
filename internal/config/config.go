package config

import (
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	HTTP        HTTPConfig
	PostgresDSN string
	RedisDSN    string
	Env         string // local, prod
}

type HTTPConfig struct {
	Port            int
	ReadTimeoutSec  int
	WriteTimeoutSec int
}

func Load() (*Config, error) {
	cfg := &Config{
		HTTP: HTTPConfig{
			Port:            getEnvAsInt("HTTP_PORT", 8080),
			ReadTimeoutSec:  getEnvAsInt("HTTP_READ_TIMEOUT", 10),
			WriteTimeoutSec: getEnvAsInt("HTTP_WRITE_TIMEOUT", 10),
		},
		PostgresDSN: getEnv("POSTGRES_DSN", "postgres://shortener:shortener_secret@localhost:5432/shortener_db?sslmode=disable"),
		RedisDSN:    getEnv("REDIS_DSN", "redis://localhost:6379/0"),
		Env:         getEnv("ENV", "local"),
	}

	if cfg.PostgresDSN == "" {
		return nil, fmt.Errorf("POSTGRES_DSN is required")
	}

	return cfg, nil
}

func getEnv(key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return defaultValue
}

func getEnvAsInt(key string, defaultValue int) int {
	valueStr := getEnv(key, "")
	if value, err := strconv.Atoi(valueStr); err == nil {
		return value
	}
	return defaultValue
}
