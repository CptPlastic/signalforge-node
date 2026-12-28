package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
)

type Config struct {
	ListenAddr                    string
	DatabaseURL                   string
	AppEnv                        string
	StackID                       string
	DeployTag                     string
	PublicBaseURL                 string
	MailFromEmail                 string
	MailFromName                  string
	MailjetAPIKey                 string
	MailjetSecretKey              string
	HubName                       string
	HubPublicURL                  string
	StreamPublicURL               string
	HubRegion                     string
	HubContact                    string
	HubFederation                 bool
	HubTrustLevel                 string
	HubTrustIssuer                string
	HubTrustCert                  string
	HubTrustExpires               int64
	HubDirectoryURL               string
	UpdateCheckURL                string
	TranscriptionWorkerToken      string
	TranscriptionMinDuration      float64
	DiscordBotWorkerToken         string
	DiscordBotInstances           []string
	AuthBootstrapEmail            string
	AuthBootstrapPassword         string
	AuthBootstrapResetPassword    bool
	AuthAutoApproveUsers          bool
	AuthPasswordLoginEnabled      bool
	ConversationGapSeconds        float64
	CallRetentionDays             int
	CallArchiveDir                string
	CallArchiveS3URI              string
	CallArchiveS3Cfg              string
	CallArchiveDeleteLocalAfterS3 bool
	CallArchiveVacuumFull         bool
	IncidentArchiveDays           int
	LogLevel                      slog.Level
}

func Load() (Config, error) {
	publicBaseURL := strings.TrimSpace(getEnv("APP_BASE_URL", ""))
	streamPublicURL, err := NormalizeStreamPublicURL(getEnv("STREAM_PUBLIC_URL", ""))
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		ListenAddr:                    getEnv("LISTEN_ADDR", ":8080"),
		DatabaseURL:                   getEnv("DATABASE_URL", "postgres://p7scanner@localhost:5432/p7scanner?sslmode=disable"),
		AppEnv:                        getEnv("APP_ENV", "development"),
		StackID:                       getFirstEnv([]string{"STACK_ID", "PORTAINER_STACK_NAME", "COMPOSE_PROJECT_NAME"}, "local"),
		DeployTag:                     getFirstEnv([]string{"DEPLOY_TAG", "IMAGE_TAG"}, "unknown"),
		PublicBaseURL:                 publicBaseURL,
		MailFromEmail:                 strings.TrimSpace(getEnv("MAIL_FROM_EMAIL", "")),
		MailFromName:                  strings.TrimSpace(getEnv("MAIL_FROM_NAME", "SignalForge Hub")),
		MailjetAPIKey:                 strings.TrimSpace(getEnv("MAILJET_API_KEY", "")),
		MailjetSecretKey:              strings.TrimSpace(getEnv("MAILJET_SECRET_KEY", "")),
		HubName:                       strings.TrimSpace(getEnv("HUB_NAME", "SignalForge Hub")),
		HubPublicURL:                  strings.TrimSpace(getEnv("HUB_PUBLIC_URL", publicBaseURL)),
		StreamPublicURL:               streamPublicURL,
		HubRegion:                     strings.TrimSpace(getEnv("HUB_REGION", "")),
		HubContact:                    strings.TrimSpace(getEnv("HUB_CONTACT", "")),
		HubFederation:                 getBoolEnv("HUB_FEDERATION_ENABLED", false),
		HubTrustLevel:                 normalizeHubTrustLevel(getEnv("HUB_TRUST_LEVEL", "community")),
		HubTrustIssuer:                strings.TrimSpace(getEnv("HUB_TRUST_ISSUER", "")),
		HubTrustCert:                  strings.TrimSpace(getEnv("HUB_TRUST_CERTIFICATE", "")),
		HubTrustExpires:               getInt64Env("HUB_TRUST_EXPIRES_AT", 0),
		HubDirectoryURL:               strings.TrimSpace(getEnv("HUB_DIRECTORY_URL", "https://signalforge.org/directory/hubs.json")),
		UpdateCheckURL:                strings.TrimSpace(getEnv("UPDATE_CHECK_URL", "https://signalforge.org/p7-scanner-update.json")),
		TranscriptionWorkerToken:      strings.TrimSpace(getEnv("TRANSCRIPTION_WORKER_TOKEN", "")),
		TranscriptionMinDuration:      getFloat64Env("TRANSCRIPTION_MIN_DURATION_SECONDS", 0.75),
		DiscordBotWorkerToken:         strings.TrimSpace(getEnv("DISCORD_BOT_WORKER_TOKEN", "")),
		DiscordBotInstances:           parseCommaList(getEnv("DISCORD_BOT_INSTANCES", "signal1")),
		AuthBootstrapEmail:            strings.ToLower(strings.TrimSpace(getEnv("AUTH_BOOTSTRAP_EMAIL", ""))),
		AuthBootstrapPassword:         strings.TrimSpace(getEnv("AUTH_BOOTSTRAP_PASSWORD", "")),
		AuthBootstrapResetPassword:    getBoolEnv("AUTH_BOOTSTRAP_RESET_PASSWORD", false),
		AuthAutoApproveUsers:          getBoolEnv("AUTH_AUTO_APPROVE_USERS", false),
		AuthPasswordLoginEnabled:      getBoolEnv("AUTH_PASSWORD_LOGIN_ENABLED", false),
		ConversationGapSeconds:        getFloat64Env("CONVERSATION_GAP_SECONDS", 4),
		CallRetentionDays:             getIntEnv("CALL_RETENTION_DAYS", 0),
		CallArchiveDir:                strings.TrimSpace(getEnv("CALL_ARCHIVE_DIR", "/data/call-archive")),
		CallArchiveS3URI:              strings.TrimSpace(getEnv("CALL_ARCHIVE_S3_URI", "")),
		CallArchiveS3Cfg:              strings.TrimSpace(getEnv("CALL_ARCHIVE_S3CFG", "/etc/signalforge/s3cfg")),
		CallArchiveDeleteLocalAfterS3: getBoolEnv("CALL_ARCHIVE_DELETE_LOCAL_AFTER_S3", false),
		CallArchiveVacuumFull:         getBoolEnv("CALL_ARCHIVE_VACUUM_FULL", true),
		IncidentArchiveDays:           getIntEnv("INCIDENT_ARCHIVE_DAYS", 365),
	}

	logLevel := getEnv("LOG_LEVEL", "info")
	if err := cfg.LogLevel.UnmarshalText([]byte(logLevel)); err != nil {
		return Config{}, fmt.Errorf("invalid LOG_LEVEL %q: %w", logLevel, err)
	}

	switch cfg.AppEnv {
	case "development", "staging", "production", "test":
	default:
		return Config{}, fmt.Errorf("invalid APP_ENV %q", cfg.AppEnv)
	}

	// If bootstrap credentials are configured, password login is implied even when
	// operators forget AUTH_PASSWORD_LOGIN_ENABLED (common in Portainer/Plesk stacks).
	if cfg.AuthBootstrapEmail != "" && cfg.AuthBootstrapPassword != "" {
		cfg.AuthPasswordLoginEnabled = true
	}
	if cfg.ConversationGapSeconds < 0 {
		cfg.ConversationGapSeconds = 0
	}

	return cfg, nil
}

// NormalizeStreamPublicURL accepts an origin such as
// https://stream.example.com or https://stream.example.com:8443.
// An empty value is valid. A non-empty value must be http(s) with a host and no path.
func NormalizeStreamPublicURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "", fmt.Errorf("invalid STREAM_PUBLIC_URL %q", raw)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("invalid STREAM_PUBLIC_URL %q", raw)
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", fmt.Errorf("STREAM_PUBLIC_URL must be an origin without a path, got %q", raw)
	}
	return parsed.Scheme + "://" + parsed.Host, nil
}

func getEnv(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

func getFirstEnv(keys []string, fallback string) string {
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return fallback
}

func getBoolEnv(key string, fallback bool) bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	value = strings.Trim(value, `"'`)
	if value == "" {
		return fallback
	}
	return value == "1" || value == "true" || value == "yes" || value == "on"
}

func getIntEnv(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	var parsed int
	if _, err := fmt.Sscanf(value, "%d", &parsed); err != nil {
		return fallback
	}
	return parsed
}

func getInt64Env(key string, fallback int64) int64 {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	var parsed int64
	if _, err := fmt.Sscanf(value, "%d", &parsed); err != nil {
		return fallback
	}
	return parsed
}

func getFloat64Env(key string, fallback float64) float64 {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	var parsed float64
	if _, err := fmt.Sscanf(value, "%f", &parsed); err != nil {
		return fallback
	}
	return parsed
}

func parseCommaList(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return []string{"signal1"}
	}
	return out
}

func normalizeHubTrustLevel(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "listed", "verified", "trusted", "official", "suspended":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return "community"
	}
}
