package config

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTP           HTTPConfig
	Logging        LoggingConfig
	Observability  ObservabilityConfig
	Upstream       UpstreamConfig
	Storage        StorageConfig
	Scraper        ScraperConfig
	LeaderElection LeaderElectionConfig
}

type HTTPConfig struct {
	ListenAddr                     string
	APIPrefix                      string
	ReadHeaderTimeout              time.Duration
	ReadTimeout                    time.Duration
	WriteTimeout                   time.Duration
	IdleTimeout                    time.Duration
	ShutdownTimeout                time.Duration
	AssetCacheMaxAge               time.Duration
	AssetCacheStaleWhileRevalidate time.Duration
	TrustedProxies                 []string
	CORSAllowedOrigins             []string
	CORSAllowedMethods             []string
	CORSAllowedHeaders             []string
	CORSExposedHeaders             []string
	CORSAllowCredentials           bool
	CORSMaxAge                     time.Duration
}

type LoggingConfig struct {
	Level  string
	Format string
}

type ObservabilityConfig struct {
	StorageScanInterval time.Duration
}

type UpstreamConfig struct {
	BaseURL             string
	APIPrefix           string
	APIKey              string
	Timeout             time.Duration
	HealthcheckInterval time.Duration
	HealthcheckTimeout  time.Duration
	ProxyPool           []ProxyConfig
}

type ProxyConfig struct {
	Name      string
	URL       string
	Type      string
	Username  string
	Password  string
	Cooldown  time.Duration
	Validated bool
}

type StorageConfig struct {
	PVCRoot           string
	LayerOverridesDir string
	ManifestPath      string
	MirrorSeedDir     string
}

type ScraperConfig struct {
	Enabled          bool
	RPS              float64
	Concurrency      int
	Interval         time.Duration
	JobTimeout       time.Duration
	MapCatalog       []MapCatalogEntry
	AssetLayers      []string
	StaticAssetNames []string
}

type LeaderElectionConfig struct {
	Enabled        bool
	LeaseName      string
	LeaseNamespace string
	LeaseDuration  time.Duration
	RenewDeadline  time.Duration
	RetryPeriod    time.Duration
	Identity       string
}

func Load() (Config, error) {
	cfg := Config{
		HTTP: HTTPConfig{
			ListenAddr:                     envString("HTTP_LISTEN_ADDR", ":8080"),
			APIPrefix:                      normalizeAPIPrefix(envString("API_PREFIX", "/api/v2")),
			ReadHeaderTimeout:              envDuration("HTTP_READ_HEADER_TIMEOUT", 5*time.Second),
			ReadTimeout:                    envDuration("HTTP_READ_TIMEOUT", 30*time.Second),
			WriteTimeout:                   envDuration("HTTP_WRITE_TIMEOUT", 60*time.Second),
			IdleTimeout:                    envDuration("HTTP_IDLE_TIMEOUT", 120*time.Second),
			ShutdownTimeout:                envDuration("HTTP_SHUTDOWN_TIMEOUT", 20*time.Second),
			AssetCacheMaxAge:               envDuration("HTTP_ASSET_CACHE_MAX_AGE", 24*time.Hour),
			AssetCacheStaleWhileRevalidate: envDuration("HTTP_ASSET_CACHE_STALE_WHILE_REVALIDATE", 7*24*time.Hour),
			TrustedProxies:                 envCSV("HTTP_TRUSTED_PROXIES", nil),
			CORSAllowedOrigins:             envCSV("HTTP_CORS_ALLOWED_ORIGINS", nil),
			CORSAllowedMethods:             normalizeMethods(envCSV("HTTP_CORS_ALLOWED_METHODS", []string{http.MethodGet, http.MethodPost, http.MethodOptions})),
			CORSAllowedHeaders:             normalizeHeaders(envCSV("HTTP_CORS_ALLOWED_HEADERS", []string{"Accept", "Accept-Language", "Content-Language", "Content-Type", "Authorization", "X-Requested-With", "X-Request-ID", "X-App-Version"})),
			CORSExposedHeaders:             normalizeHeaders(envCSV("HTTP_CORS_EXPOSED_HEADERS", []string{"X-Request-ID"})),
			CORSAllowCredentials:           envBool("HTTP_CORS_ALLOW_CREDENTIALS", false),
			CORSMaxAge:                     envDuration("HTTP_CORS_MAX_AGE", 24*time.Hour),
		},
		Logging: LoggingConfig{
			Level:  strings.ToLower(envString("LOG_LEVEL", "info")),
			Format: strings.ToLower(envString("LOG_FORMAT", "json")),
		},
		Observability: ObservabilityConfig{
			StorageScanInterval: envDuration("OBSERVABILITY_STORAGE_SCAN_INTERVAL", time.Minute),
		},
		Upstream: UpstreamConfig{
			BaseURL:             strings.TrimRight(envString("UPSTREAM_BASE_URL", "https://squadcalc.app"), "/"),
			APIPrefix:           normalizeAPIPrefix(envString("API_PREFIX", "/api/v2")),
			APIKey:              envString("UPSTREAM_API_KEY", ""),
			Timeout:             envDuration("UPSTREAM_TIMEOUT", 30*time.Second),
			HealthcheckInterval: envDuration("HEALTHCHECK_INTERVAL", 15*time.Second),
			HealthcheckTimeout:  envDuration("HEALTHCHECK_TIMEOUT", 5*time.Second),
			ProxyPool:           parseProxyPool(envString("PROXY_POOL", "")),
		},
		Storage: StorageConfig{
			PVCRoot:           envString("PVC_ROOT", "./pvc"),
			LayerOverridesDir: envString("LAYER_OVERRIDES_DIR", "./data/layer-overrides"),
			ManifestPath:      envString("MANIFEST_PATH", "./pvc/.manifest.json"),
			MirrorSeedDir:     envString("MIRROR_SEED_DIR", "/app/pvc-seed"),
		},
		Scraper: ScraperConfig{
			Enabled:          envBool("SCRAPER_ENABLED", true),
			RPS:              envFloat("SCRAPER_RPS", 1.5),
			Concurrency:      envInt("SCRAPER_CONCURRENCY", 4),
			Interval:         envDuration("SCRAPER_INTERVAL", 30*time.Minute),
			JobTimeout:       envDuration("SCRAPER_JOB_TIMEOUT", 30*time.Second),
			MapCatalog:       parseMapCatalog(envString("SCRAPER_MAP_CATALOG", "")),
			AssetLayers:      envCSV("SCRAPER_ASSET_LAYERS", []string{"basemap", "terrainmap", "topomap"}),
			StaticAssetNames: envCSV("SCRAPER_STATIC_ASSET_NAMES", []string{"heightmap.json"}),
		},
		LeaderElection: LeaderElectionConfig{
			Enabled:        envBool("LEADER_ELECTION_ENABLED", true),
			LeaseName:      envString("LEASE_NAME", "squadcalcapi-leader"),
			LeaseNamespace: envString("LEASE_NAMESPACE", envString("POD_NAMESPACE", "default")),
			LeaseDuration:  envDuration("LEASE_DURATION", 15*time.Second),
			RenewDeadline:  envDuration("LEASE_RENEW_DEADLINE", 10*time.Second),
			RetryPeriod:    envDuration("LEASE_RETRY_PERIOD", 2*time.Second),
			Identity:       envString("POD_NAME", hostnameOr("squadcalcapi")),
		},
	}

	if len(cfg.Scraper.MapCatalog) == 0 {
		cfg.Scraper.MapCatalog = DefaultMapCatalog
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func (c Config) Validate() error {
	var errs []error

	if c.HTTP.ListenAddr == "" {
		errs = append(errs, errors.New("HTTP_LISTEN_ADDR must not be empty"))
	}
	if c.HTTP.APIPrefix == "" || !strings.HasPrefix(c.HTTP.APIPrefix, "/") {
		errs = append(errs, errors.New("API_PREFIX must start with '/'"))
	}
	if c.HTTP.AssetCacheMaxAge < 0 {
		errs = append(errs, errors.New("HTTP_ASSET_CACHE_MAX_AGE must be >= 0"))
	}
	if c.HTTP.AssetCacheStaleWhileRevalidate < 0 {
		errs = append(errs, errors.New("HTTP_ASSET_CACHE_STALE_WHILE_REVALIDATE must be >= 0"))
	}
	if c.HTTP.CORSAllowCredentials {
		for _, origin := range c.HTTP.CORSAllowedOrigins {
			if strings.TrimSpace(origin) == "*" {
				errs = append(errs, errors.New("HTTP_CORS_ALLOWED_ORIGINS must not contain '*' when HTTP_CORS_ALLOW_CREDENTIALS is true"))
				break
			}
		}
	}
	if c.Upstream.BaseURL == "" {
		errs = append(errs, errors.New("UPSTREAM_BASE_URL must not be empty"))
	}
	if c.Observability.StorageScanInterval <= 0 {
		errs = append(errs, errors.New("OBSERVABILITY_STORAGE_SCAN_INTERVAL must be > 0"))
	}
	if _, err := url.Parse(c.Upstream.BaseURL); err != nil {
		errs = append(errs, fmt.Errorf("UPSTREAM_BASE_URL is invalid: %w", err))
	}
	if c.Upstream.APIKey == "" {
		errs = append(errs, errors.New("UPSTREAM_API_KEY must not be empty"))
	}
	if c.Storage.PVCRoot == "" {
		errs = append(errs, errors.New("PVC_ROOT must not be empty"))
	}
	if c.Storage.LayerOverridesDir == "" {
		errs = append(errs, errors.New("LAYER_OVERRIDES_DIR must not be empty"))
	}
	if c.Storage.MirrorSeedDir == "" {
		errs = append(errs, errors.New("MIRROR_SEED_DIR must not be empty"))
	}
	if c.Scraper.Enabled {
		if c.Scraper.RPS <= 0 {
			errs = append(errs, errors.New("SCRAPER_RPS must be > 0"))
		}
		if c.Scraper.Concurrency <= 0 {
			errs = append(errs, errors.New("SCRAPER_CONCURRENCY must be > 0"))
		}
	}
	if c.LeaderElection.Enabled {
		if c.LeaderElection.LeaseName == "" {
			errs = append(errs, errors.New("LEASE_NAME must not be empty"))
		}
		if c.LeaderElection.LeaseNamespace == "" {
			errs = append(errs, errors.New("LEASE_NAMESPACE must not be empty"))
		}
		if c.LeaderElection.LeaseDuration <= c.LeaderElection.RenewDeadline {
			errs = append(errs, errors.New("LEASE_DURATION must be greater than LEASE_RENEW_DEADLINE"))
		}
		if c.LeaderElection.RenewDeadline <= c.LeaderElection.RetryPeriod {
			errs = append(errs, errors.New("LEASE_RENEW_DEADLINE must be greater than LEASE_RETRY_PERIOD"))
		}
	}

	return errors.Join(errs...)
}

func normalizeAPIPrefix(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "/api/v2"
	}
	if !strings.HasPrefix(value, "/") {
		value = "/" + value
	}
	return strings.TrimRight(value, "/")
}

func envString(key string, fallback string) string {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func envBool(key string, fallback bool) bool {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	parsed, err := strconv.ParseBool(strings.TrimSpace(value))
	if err != nil {
		return fallback
	}
	return parsed
}

func envInt(key string, fallback int) int {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return fallback
	}
	return parsed
}

func envFloat(key string, fallback float64) float64 {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil {
		return fallback
	}
	return parsed
}

func envDuration(key string, fallback time.Duration) time.Duration {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	parsed, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil {
		return fallback
	}
	return parsed
}

func envCSV(key string, fallback []string) []string {
	value, ok := os.LookupEnv(key)
	if !ok {
		return append([]string(nil), fallback...)
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		out = append(out, part)
	}
	if len(out) == 0 {
		return append([]string(nil), fallback...)
	}
	return out
}

func normalizeMethods(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.ToUpper(strings.TrimSpace(value))
		if value == "" {
			continue
		}
		out = append(out, value)
	}
	return out
}

func normalizeHeaders(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = http.CanonicalHeaderKey(strings.TrimSpace(value))
		if value == "" {
			continue
		}
		out = append(out, value)
	}
	return out
}

func parseProxyPool(raw string) []ProxyConfig {
	if strings.TrimSpace(raw) == "" {
		return nil
	}

	entries := strings.Split(raw, ",")
	proxies := make([]ProxyConfig, 0, len(entries))
	for idx, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}

		parsed, err := url.Parse(entry)
		if err != nil {
			continue
		}

		name := parsed.Host
		if name == "" {
			name = fmt.Sprintf("proxy-%d", idx+1)
		}

		proxy := ProxyConfig{
			Name:      name,
			URL:       entry,
			Type:      strings.ToLower(parsed.Scheme),
			Cooldown:  30 * time.Second,
			Validated: true,
		}

		if parsed.User != nil {
			proxy.Username = parsed.User.Username()
			password, _ := parsed.User.Password()
			proxy.Password = password
		}

		proxies = append(proxies, proxy)
	}

	return proxies
}

func parseMapCatalog(raw string) []MapCatalogEntry {
	if strings.TrimSpace(raw) == "" {
		return nil
	}

	entries := strings.Split(raw, ",")
	out := make([]MapCatalogEntry, 0, len(entries))
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}

		parts := strings.SplitN(entry, ":", 2)
		if len(parts) != 2 {
			continue
		}

		name := strings.TrimSpace(parts[0])
		slug := strings.TrimSpace(parts[1])
		if name == "" || slug == "" {
			continue
		}

		out = append(out, MapCatalogEntry{Name: name, Slug: slug})
	}

	return out
}

func hostnameOr(fallback string) string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		return fallback
	}
	return name
}
