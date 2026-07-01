// Package config loads all application configuration from YAML files and environment variables.
// Load order: built-in defaults → /config/app.yaml → /config/llm.yaml → env vars (highest precedence).
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"encoding/base64"

	"gopkg.in/yaml.v3"
)

// Config is the root configuration for the application.
type Config struct {
	Server        ServerConfig
	Billing       BillingConfig
	Tenancy       TenancyConfig
	Extraction    ExtractionConfig
	LLM           LLMConfig
	Observability ObservabilityConfig
	Features      FeatureFlags

	// Secrets — loaded from environment variables only, never from YAML files.
	Secrets SecretsConfig
}

// ServerConfig controls HTTP server behaviour.
type ServerConfig struct {
	Port           int             `yaml:"port"`
	CORSOrigins    []string        `yaml:"cors_origins"`
	MaxUploadBytes int64           `yaml:"max_upload_bytes"`
	ReadTimeout    time.Duration   `yaml:"read_timeout"`
	WriteTimeout   time.Duration   `yaml:"write_timeout"`
	IdleTimeout    time.Duration   `yaml:"idle_timeout"`
	RateLimit      RateLimitConfig `yaml:"rate_limit"`
}

type RateLimitConfig struct {
	AuthPerMinute   int `yaml:"auth_per_minute"`
	SearchPerMinute int `yaml:"search_per_minute"`
}

// TierConfig holds quota limits for a billing tier.
type TierConfig struct {
	MaxUploadsPerMonth  int  `yaml:"max_uploads_per_month"`
	MaxSearchesPerMonth int  `yaml:"max_searches_per_month"`
	SemanticSearch      bool `yaml:"semantic_search_enabled"`
}

// BillingConfig defines per-tier resource limits.
type BillingConfig struct {
	FreeTier    TierConfig `yaml:"free_tier"`
	PremiumTier TierConfig `yaml:"premium_tier"`
}

// TenancyConfig holds tenancy routing configuration.
type TenancyConfig struct {
	SharedBucket                 string `yaml:"shared_bucket"`
	DedicatedProvisioningEnabled bool   `yaml:"dedicated_provisioning_enabled"`
	MaxCachedConnectionPools     int    `yaml:"max_cached_connection_pools"`
}

// ExtractionConfig controls document text extraction behaviour.
type ExtractionConfig struct {
	OCREnabled bool   `yaml:"ocr_enabled"`
	OCRURL     string `yaml:"ocr_url"`
}

// LLMProviderConfig holds per-provider settings.
type LLMProviderConfig struct {
	BaseURL    string `yaml:"base_url"`
	EmbedModel string `yaml:"embed_model"`
	ChatModel  string `yaml:"chat_model"`
}

// LLMConfig is merged from llm-defaults ConfigMap and env overrides.
type LLMConfig struct {
	DefaultProvider string                       `yaml:"default_provider"`
	Providers       map[string]LLMProviderConfig `yaml:"providers"`
}

// ObservabilityConfig controls metrics, tracing, and log behaviour.
type ObservabilityConfig struct {
	LogLevel         string  `yaml:"log_level"`
	LogFormat        string  `yaml:"log_format"`
	Environment      string  `yaml:"environment"`
	MetricsEnabled   bool    `yaml:"metrics_enabled"`
	TracingEnabled   bool    `yaml:"tracing_enabled"`
	OTLPEndpoint     string  `yaml:"otlp_endpoint"`
	ServiceName      string  `yaml:"service_name"`
	TraceSampleRatio float64 `yaml:"trace_sample_ratio"`
}

// FeatureFlags toggles optional features without code changes.
type FeatureFlags struct {
	EasterEggsEnabled bool `yaml:"easter_eggs_enabled"`
	OAuthEnabled      bool `yaml:"oauth_enabled"`
}

// SecretsConfig holds sensitive values loaded exclusively from environment variables.
type SecretsConfig struct {
	ControlDBDSN   string // CONTROL_DB_DSN — control plane Postgres connection string
	SharedDBDSN    string // SHARED_DB_DSN  — shared data plane Postgres connection string
	DedicatedDBDSN string // DEDICATED_DB_DSN — local/demo dedicated data plane connection string
	JWTSecret      string // JWT_SECRET
	EncryptionKey  string // ENCRYPTION_KEY — AES-GCM key for BYOK API keys
	MinioAccessKey string // MINIO_ACCESS_KEY
	MinioSecretKey string // MINIO_SECRET_KEY
	MinioEndpoint  string // MINIO_ENDPOINT (default: minio:9000)
	RedisURL       string // REDIS_URL
}

// defaults returns a Config with sensible fallback values.
func defaults() *Config {
	return &Config{
		Server: ServerConfig{
			Port:           8080,
			CORSOrigins:    []string{"http://localhost:3000"},
			MaxUploadBytes: 52_428_800, // 50 MiB
			ReadTimeout:    15 * time.Second,
			WriteTimeout:   30 * time.Second,
			IdleTimeout:    60 * time.Second,
			RateLimit: RateLimitConfig{
				AuthPerMinute:   20,
				SearchPerMinute: 60,
			},
		},
		Billing: BillingConfig{
			FreeTier: TierConfig{
				MaxUploadsPerMonth:  50,
				MaxSearchesPerMonth: 200,
				SemanticSearch:      false,
			},
			PremiumTier: TierConfig{
				MaxUploadsPerMonth:  5000,
				MaxSearchesPerMonth: 50000,
				SemanticSearch:      true,
			},
		},
		Tenancy: TenancyConfig{
			SharedBucket:                 "shared-bucket",
			DedicatedProvisioningEnabled: true,
			MaxCachedConnectionPools:     50,
		},
		Extraction: ExtractionConfig{
			OCREnabled: false,
		},
		LLM: LLMConfig{
			DefaultProvider: "noop",
			Providers: map[string]LLMProviderConfig{
				"noop": {EmbedModel: "noop", ChatModel: "noop"},
			},
		},
		Observability: ObservabilityConfig{
			LogLevel:         "info",
			LogFormat:        "json",
			Environment:      "local",
			MetricsEnabled:   true,
			TracingEnabled:   false,
			ServiceName:      "paper-trail",
			TraceSampleRatio: 0.1,
		},
		Features: FeatureFlags{
			EasterEggsEnabled: false,
			OAuthEnabled:      false,
		},
	}
}

// Load reads configuration in priority order:
// defaults → /config/app.yaml → /config/llm.yaml → environment variables.
func Load() (*Config, error) {
	cfg := defaults()

	if err := loadYAML("/config/app.yaml", cfg); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("config: loading app.yaml: %w", err)
	}

	if err := loadLLMYAML("/config/llm.yaml", cfg); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("config: loading llm.yaml: %w", err)
	}

	applyEnvOverrides(cfg)

	if err := validateSecrets(&cfg.Secrets); err != nil {
		return nil, err
	}

	return cfg, nil
}

// appYAML is the on-disk shape of /config/app.yaml.
type appYAML struct {
	Server        ServerConfig        `yaml:"server"`
	Billing       BillingConfig       `yaml:"billing"`
	Tenancy       TenancyConfig       `yaml:"tenancy"`
	Extraction    ExtractionConfig    `yaml:"extraction"`
	Features      FeatureFlags        `yaml:"features"`
	Observability ObservabilityConfig `yaml:"observability"`
}

func loadYAML(path string, cfg *Config) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	var a appYAML
	if err := yaml.NewDecoder(f).Decode(&a); err != nil {
		return fmt.Errorf("yaml decode %s: %w", path, err)
	}

	// Only override non-zero fields from YAML.
	if a.Server.Port != 0 {
		cfg.Server.Port = a.Server.Port
	}
	if len(a.Server.CORSOrigins) > 0 {
		cfg.Server.CORSOrigins = a.Server.CORSOrigins
	}
	if a.Server.MaxUploadBytes != 0 {
		cfg.Server.MaxUploadBytes = a.Server.MaxUploadBytes
	}
	if a.Server.RateLimit.AuthPerMinute != 0 {
		cfg.Server.RateLimit.AuthPerMinute = a.Server.RateLimit.AuthPerMinute
	}
	if a.Server.RateLimit.SearchPerMinute != 0 {
		cfg.Server.RateLimit.SearchPerMinute = a.Server.RateLimit.SearchPerMinute
	}
	if a.Billing.FreeTier.MaxUploadsPerMonth != 0 {
		cfg.Billing.FreeTier = a.Billing.FreeTier
	}
	if a.Billing.PremiumTier.MaxUploadsPerMonth != 0 {
		cfg.Billing.PremiumTier = a.Billing.PremiumTier
	}
	if a.Tenancy.SharedBucket != "" {
		cfg.Tenancy.SharedBucket = a.Tenancy.SharedBucket
	}
	if a.Tenancy.MaxCachedConnectionPools != 0 {
		cfg.Tenancy.MaxCachedConnectionPools = a.Tenancy.MaxCachedConnectionPools
	}
	cfg.Tenancy.DedicatedProvisioningEnabled = a.Tenancy.DedicatedProvisioningEnabled
	cfg.Extraction = a.Extraction
	cfg.Features = a.Features
	if a.Observability.ServiceName != "" || a.Observability.Environment != "" {
		cfg.Observability = a.Observability
	}

	return nil
}

// llmYAML is the on-disk shape of /config/llm.yaml.
type llmYAML struct {
	DefaultProvider string                       `yaml:"default_provider"`
	Providers       map[string]LLMProviderConfig `yaml:"providers"`
}

func loadLLMYAML(path string, cfg *Config) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	var l llmYAML
	if err := yaml.NewDecoder(f).Decode(&l); err != nil {
		return fmt.Errorf("yaml decode %s: %w", path, err)
	}

	if l.DefaultProvider != "" {
		cfg.LLM.DefaultProvider = l.DefaultProvider
	}
	if len(l.Providers) > 0 {
		cfg.LLM.Providers = l.Providers
	}

	return nil
}

// applyEnvOverrides reads well-known environment variables, letting ops override
// anything without redeploying a ConfigMap. Secrets are read here exclusively.
func applyEnvOverrides(cfg *Config) {
	// Secrets — mandatory values sourced only from env.
	cfg.Secrets.ControlDBDSN = os.Getenv("CONTROL_DB_DSN")
	cfg.Secrets.SharedDBDSN = os.Getenv("SHARED_DB_DSN")
	cfg.Secrets.DedicatedDBDSN = os.Getenv("DEDICATED_DB_DSN")
	cfg.Secrets.JWTSecret = os.Getenv("JWT_SECRET")
	cfg.Secrets.EncryptionKey = os.Getenv("ENCRYPTION_KEY")
	cfg.Secrets.MinioAccessKey = os.Getenv("MINIO_ACCESS_KEY")
	cfg.Secrets.MinioSecretKey = os.Getenv("MINIO_SECRET_KEY")
	cfg.Secrets.RedisURL = os.Getenv("REDIS_URL")

	if v := os.Getenv("MINIO_ENDPOINT"); v != "" {
		cfg.Secrets.MinioEndpoint = v
	} else {
		cfg.Secrets.MinioEndpoint = "minio:9000"
	}

	// Optional env overrides for non-secret settings.
	if v := os.Getenv("SERVER_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			cfg.Server.Port = p
		}
	}
	if v := os.Getenv("LOG_LEVEL"); v != "" {
		cfg.Observability.LogLevel = v
	}
	if v := os.Getenv("LOG_FORMAT"); v != "" {
		cfg.Observability.LogFormat = v
	}
	if v := os.Getenv("SERVICE_NAME"); v != "" {
		cfg.Observability.ServiceName = v
	}
	if v := os.Getenv("DEPLOYMENT_ENVIRONMENT"); v != "" {
		cfg.Observability.Environment = v
	}
	if v := os.Getenv("TRACE_SAMPLE_RATIO"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			cfg.Observability.TraceSampleRatio = f
		}
	}
	if v := os.Getenv("LLM_DEFAULT_PROVIDER"); v != "" {
		cfg.LLM.DefaultProvider = v
	}
	if v := os.Getenv("EASTER_EGGS_ENABLED"); v != "" {
		cfg.Features.EasterEggsEnabled = strings.EqualFold(v, "true") || v == "1"
	}
	if v := os.Getenv("TRACING_ENABLED"); v != "" {
		cfg.Observability.TracingEnabled = strings.EqualFold(v, "true") || v == "1"
	}
	if v := os.Getenv("OTLP_ENDPOINT"); v != "" {
		cfg.Observability.OTLPEndpoint = v
	}
	if v := os.Getenv("OCR_URL"); v != "" {
		cfg.Extraction.OCRURL = v
		cfg.Extraction.OCREnabled = true
	}
	if v := os.Getenv("OCR_ENABLED"); v != "" {
		cfg.Extraction.OCREnabled = strings.EqualFold(v, "true") || v == "1"
	}
}

// validateSecrets returns an error listing every missing or weak required secret.
func validateSecrets(s *SecretsConfig) error {
	var missing []string
	if s.ControlDBDSN == "" {
		missing = append(missing, "CONTROL_DB_DSN")
	}
	if s.SharedDBDSN == "" {
		missing = append(missing, "SHARED_DB_DSN")
	}
	if s.JWTSecret == "" {
		missing = append(missing, "JWT_SECRET")
	}
	if s.EncryptionKey == "" {
		missing = append(missing, "ENCRYPTION_KEY")
	}
	if len(missing) > 0 {
		return fmt.Errorf("config: missing required environment variables: %s", strings.Join(missing, ", "))
	}

	const minJWTSecretLen = 32
	if len(s.JWTSecret) < minJWTSecretLen {
		return fmt.Errorf("config: JWT_SECRET must be at least %d characters", minJWTSecretLen)
	}

	if !validEncryptionKey(s.EncryptionKey) {
		return fmt.Errorf("config: ENCRYPTION_KEY must be 32 bytes (base64-encoded or raw)")
	}

	return nil
}

func validEncryptionKey(key string) bool {
	if decoded, err := base64.StdEncoding.DecodeString(key); err == nil && len(decoded) == 32 {
		return true
	}
	return len(key) == 32
}
