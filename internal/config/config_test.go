package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("GRPC_PORT", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("SYNC_INTERVAL", "")
	t.Setenv("SYNC_BATCH_SIZE", "")

	cfg := Load()
	if cfg.Port != ":8080" {
		t.Fatalf("unexpected port: %s", cfg.Port)
	}
	if cfg.GRPCPort != ":9090" {
		t.Fatalf("unexpected grpc port: %s", cfg.GRPCPort)
	}
	if cfg.DatabaseURL == "" {
		t.Fatal("database url must not be empty")
	}
	if cfg.SyncInterval != 5*time.Second {
		t.Fatalf("unexpected sync interval: %s", cfg.SyncInterval)
	}
	if cfg.SyncBatchSize != 1000 {
		t.Fatalf("unexpected sync batch size: %d", cfg.SyncBatchSize)
	}
	if cfg.ShutdownTimeout != 10*time.Second {
		t.Fatalf("unexpected shutdown timeout: %s", cfg.ShutdownTimeout)
	}
}

func TestLoadCustomAndInvalidValues(t *testing.T) {
	t.Setenv("PORT", "18080")
	t.Setenv("GRPC_PORT", "19090")
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("SYNC_INTERVAL", "10s")
	t.Setenv("SYNC_BATCH_SIZE", "250")

	cfg := Load()
	if cfg.Port != ":18080" || cfg.GRPCPort != ":19090" {
		t.Fatalf("unexpected ports: %+v", cfg)
	}
	if cfg.DatabaseURL != "postgres://x" {
		t.Fatalf("unexpected database url: %s", cfg.DatabaseURL)
	}
	if cfg.SyncInterval != 10*time.Second {
		t.Fatalf("unexpected sync interval: %s", cfg.SyncInterval)
	}
	if cfg.SyncBatchSize != 250 {
		t.Fatalf("unexpected sync batch size: %d", cfg.SyncBatchSize)
	}

	t.Setenv("SYNC_INTERVAL", "bad")
	t.Setenv("SYNC_BATCH_SIZE", "-1")
	cfg = Load()
	if cfg.SyncInterval != 5*time.Second {
		t.Fatalf("invalid interval must fallback to default, got: %s", cfg.SyncInterval)
	}
	if cfg.SyncBatchSize != 1000 {
		t.Fatalf("invalid batch size must fallback to default, got: %d", cfg.SyncBatchSize)
	}
}

