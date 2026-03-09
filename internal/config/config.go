package config

import (
	"os"
	"time"
)

type Config struct {
	Port            string
	GRPCPort        string
	PolicyPath      string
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

	return Config{
		Port:            ":" + port,
		GRPCPort:        ":" + grpcPort,
		PolicyPath:      policyPath,
		ShutdownTimeout: 10 * time.Second,
	}
}
