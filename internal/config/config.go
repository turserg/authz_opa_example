package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	Port            string
	GRPCPort        string
	DatabaseURL     string
	SyncInterval    time.Duration
	SyncBatchSize   int
	ShutdownTimeout time.Duration
}

func Load() Config {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	grpcPort := os.Getenv("GRPC_PORT")
	if grpcPort == "" {
		grpcPort = "9090"
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		databaseURL = "postgres://authz:authz@localhost:5432/authz?sslmode=disable"
	}

	syncInterval := 5 * time.Second
	if value := os.Getenv("SYNC_INTERVAL"); value != "" {
		parsed, err := time.ParseDuration(value)
		if err == nil && parsed > 0 {
			syncInterval = parsed
		}
	}

	syncBatchSize := 1000
	if value := os.Getenv("SYNC_BATCH_SIZE"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err == nil && parsed > 0 {
			syncBatchSize = parsed
		}
	}

	return Config{
		Port:            ":" + port,
		GRPCPort:        ":" + grpcPort,
		DatabaseURL:     databaseURL,
		SyncInterval:    syncInterval,
		SyncBatchSize:   syncBatchSize,
		ShutdownTimeout: 10 * time.Second,
	}
}
