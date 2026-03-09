package config

import (
	"os"
	"time"
)

type Config struct {
	Port            string
	GRPCPort        string
	PolicyPath      string
	DatabaseURL     string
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

	policyPath := os.Getenv("POLICY_PATH")
	if policyPath == "" {
		policyPath = "./policies/authz.rego"
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		databaseURL = "postgres://authz:authz@localhost:5432/authz?sslmode=disable"
	}

	return Config{
		Port:            ":" + port,
		GRPCPort:        ":" + grpcPort,
		PolicyPath:      policyPath,
		DatabaseURL:     databaseURL,
		ShutdownTimeout: 10 * time.Second,
	}
}
