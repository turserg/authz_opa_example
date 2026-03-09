package config

import (
	"os"
	"time"
)

type Config struct {
	Port            string
	GRPCPort        string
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

	return Config{
		Port:            ":" + port,
		GRPCPort:        ":" + grpcPort,
		ShutdownTimeout: 10 * time.Second,
	}
}
