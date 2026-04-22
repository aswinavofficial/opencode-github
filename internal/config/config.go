package config

import (
	"fmt"
	"os"
	"strconv"
)

// Config holds all configuration for the GitHub App server.
type Config struct {
	// GitHub App credentials
	AppID          int64
	PrivateKeyPath string
	PrivateKey     []byte
	WebhookSecret  string

	// Server settings
	Port string

	// AI provider configuration
	// Provider is one of: opencode, openai, anthropic, google
	Provider string
	Model    string
	APIKey   string

	// opencode-specific settings
	OpenCodeBin string
}

// Load reads configuration from environment variables.
func Load() (*Config, error) {
	appIDStr := os.Getenv("GITHUB_APP_ID")
	if appIDStr == "" {
		return nil, fmt.Errorf("GITHUB_APP_ID is required")
	}
	appID, err := strconv.ParseInt(appIDStr, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid GITHUB_APP_ID: %w", err)
	}

	webhookSecret := os.Getenv("GITHUB_WEBHOOK_SECRET")
	if webhookSecret == "" {
		return nil, fmt.Errorf("GITHUB_WEBHOOK_SECRET is required")
	}

	cfg := &Config{
		AppID:         appID,
		WebhookSecret: webhookSecret,
		Port:          getEnvOrDefault("PORT", "8080"),
		Provider:      getEnvOrDefault("AI_PROVIDER", "opencode"),
		Model:         getEnvOrDefault("AI_MODEL", ""),
		APIKey:        os.Getenv("AI_API_KEY"),
		OpenCodeBin:   getEnvOrDefault("OPENCODE_BIN", "opencode"),
	}

	// Load the GitHub App private key – prefer inline PEM, fall back to file path.
	pemData := os.Getenv("GITHUB_PRIVATE_KEY")
	if pemData != "" {
		cfg.PrivateKey = []byte(pemData)
	} else {
		keyPath := os.Getenv("GITHUB_PRIVATE_KEY_PATH")
		if keyPath == "" {
			return nil, fmt.Errorf("either GITHUB_PRIVATE_KEY or GITHUB_PRIVATE_KEY_PATH is required")
		}
		cfg.PrivateKeyPath = keyPath
		data, err := os.ReadFile(keyPath)
		if err != nil {
			return nil, fmt.Errorf("reading private key file %s: %w", keyPath, err)
		}
		cfg.PrivateKey = data
	}

	return cfg, nil
}

func getEnvOrDefault(key, defaultVal string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultVal
}
