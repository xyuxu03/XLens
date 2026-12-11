package config

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/confmap"
	"github.com/knadh/koanf/providers/file"
	koanf "github.com/knadh/koanf/v2"
)

type Config struct {
	Listen   string         `koanf:"listen"`
	DataDir  string         `koanf:"data_dir"`
	Log      LogConfig      `koanf:"log"`
	Database DatabaseConfig `koanf:"database"`
	Events   EventsConfig   `koanf:"events"`
	Engine   EngineConfig   `koanf:"engine"`
	Policy   PolicyConfig   `koanf:"policy"`
	Auth     AuthConfig     `koanf:"auth"`
	Adapters AdaptersConfig `koanf:"adapters"`
	Enrich   EnrichConfig   `koanf:"enrich"`
	Notify   NotifyConfig   `koanf:"notify"`
}

// EnrichConfig configures outbound asset enrichment lookups.
type EnrichConfig struct {
	ICP    ICPConfig    `koanf:"icp"`
	GitHub GitHubConfig `koanf:"github"`
	CVE    CVEConfig    `koanf:"cve"`
}

// GitHubConfig configures free GitHub code-search leak monitoring. A token is
// required; an empty token disables the feature in the console.
type GitHubConfig struct {
	Token   string        `koanf:"token"`
	BaseURL string        `koanf:"base_url"`
	Timeout time.Duration `koanf:"timeout"`
}

// CVEConfig configures NVD CVE search. The API is free without a key; a key
// only raises the rate limit.
type CVEConfig struct {
	APIKey  string        `koanf:"api_key"`
	BaseURL string        `koanf:"base_url"`
	Timeout time.Duration `koanf:"timeout"`
}

// ICPConfig configures the MIIT ICP filing query client. The official API is
// rate-limited and WAF-protected, so requests are serialized and spaced.
type ICPConfig struct {
	Enabled bool `koanf:"enabled"`
	// Proxy / Proxies are optional egress options. A proxy pool lowers the
	// safe request interval and lets a blocked proxy be parked.
	Proxy           string        `koanf:"proxy"`
	Proxies         []string      `koanf:"proxies"`
	Interval        time.Duration `koanf:"interval"`
	ProxiedInterval time.Duration `koanf:"proxied_interval"`
	Timeout         time.Duration `koanf:"timeout"`
	WAFCooldown     time.Duration `koanf:"waf_cooldown"`
	MaxAttempts     int           `koanf:"max_attempts"`
	UseLocalIPv6    bool          `koanf:"use_local_ipv6"`
}

// NotifyConfig configures outbound notifications (M11). ConsoleURL is the
// console base used to build scan links in messages (empty = no link).
type NotifyConfig struct {
	ConsoleURL string `koanf:"console_url"`
}

// EventsConfig holds scan_event retention. Events are diagnostic/replay
// data; retention bounds table growth in the PostgreSQL database (ADR 0007).
type EventsConfig struct {
	// RetentionDays deletes scan events older than N days (boot + every 6h);
	// 0 keeps events forever.
	RetentionDays int `koanf:"retention_days"`
}

// AuthConfig holds the account-system settings. Agent access goes through
// console-issued MCP tokens (settings → MCP).
type AuthConfig struct {
	// JWTSecret signs session tokens. When empty, a random secret is
	// generated once and persisted to <data_dir>/auth-secret.
	JWTSecret string `koanf:"jwt_secret"`
	// AccessTTL is the access token lifetime (default 2h).
	AccessTTL time.Duration `koanf:"access_ttl"`
	// RefreshTTL is the refresh token lifetime (default 168h = 7d).
	RefreshTTL time.Duration `koanf:"refresh_ttl"`
}

type AdaptersConfig struct {
	Subfinder    SubfinderConfig    `koanf:"subfinder"`
	DNSX         DNSXConfig         `koanf:"dnsx"`
	Nuclei       NucleiConfig       `koanf:"nuclei"`
	Katana       KatanaConfig       `koanf:"katana"`
	Naabu        NaabuConfig        `koanf:"naabu"`
	RuntimeCrawl RuntimeCrawlConfig `koanf:"runtime_crawl"`
}

// RuntimeCrawlConfig configures the optional browser runtime. ChromePath is
// an explicit local Chrome/Chromium binary; empty uses the standard install
// paths. XLens never downloads a browser.
type RuntimeCrawlConfig struct {
	ChromePath string `koanf:"chrome_path"`
}

type NucleiConfig struct {
	// TemplateDirs are the nuclei template directories (each loaded
	// recursively, so a full nuclei-templates checkout with http/ dns/ dast/
	// ... subdirs works as-is). Empty = the default convention path
	// <data>/nuclei/ (the release places the complete upstream catalog
	// and curated templates directly there). If the resolved
	// directories hold no templates, vuln_scan is disabled
	// (vuln_configured=false) instead of silently returning zero findings.
	TemplateDirs         []string      `koanf:"template_dirs"`
	Severities           string        `koanf:"severities"`
	Tags                 []string      `koanf:"tags"`
	TemplateThreads      int           `koanf:"template_threads"`
	HostThreads          int           `koanf:"host_threads"`
	Timeout              time.Duration `koanf:"timeout"`
	RestrictLocalNetwork bool          `koanf:"restrict_local_network"`
}

type KatanaConfig struct {
	Depth       int           `koanf:"depth"`
	RateLimit   int           `koanf:"rate_limit"`
	Concurrency int           `koanf:"concurrency"`
	Timeout     time.Duration `koanf:"timeout"`
	// KnownFiles: "" | robots | sitemap | all (default all).
	KnownFiles string `koanf:"known_files"`
	// FormExtraction / ScrapeJSResponses default on (endpoint surface).
	FormExtraction    bool `koanf:"form_extraction"`
	ScrapeJSResponses bool `koanf:"scrape_js_responses"`
	// JSLuice enables katana's deeper JS parser (-jsl). Off by default:
	// memory intensive on large bundles.
	JSLuice bool `koanf:"jsluice"`
	// AutomaticFormFill enables experimental form submission. Off by default
	// because it mutates the target.
	AutomaticFormFill bool `koanf:"automatic_form_fill"`
	// MaxPages / MaxResults / MaxBodyBytes bound a single crawl.
	MaxPages     int   `koanf:"max_pages"`
	MaxResults   int   `koanf:"max_results"`
	MaxBodyBytes int64 `koanf:"max_body_bytes"`
}

type NaabuConfig struct {
	ScanMode string        `koanf:"scan_mode"`
	Rate     int           `koanf:"rate"`
	Retries  int           `koanf:"retries"`
	Timeout  time.Duration `koanf:"timeout"`
	// PortPreset selects the default port coverage: common | top-1000 | full |
	// custom. "common" (default) = the curated red-team port set (~75); the
	// others use naabu's built-in shorthand. The network/full discovery
	// strategies were scanning only 80,443 before this field existed.
	PortPreset string `koanf:"port_preset"`
	// Ports is an explicit comma-separated port list (overrides preset); used
	// by the "custom" preset or any per-scan override.
	Ports string `koanf:"ports"`
	// TopPorts is a naabu shorthand ("top-1000" or "full"); overrides preset.
	TopPorts string `koanf:"top_ports"`
}

type SubfinderConfig struct {
	Sources        []string `koanf:"sources"`
	ExcludeSources []string `koanf:"exclude_sources"`
}

type DNSXConfig struct {
	Resolvers   []string `koanf:"resolvers"`
	Concurrency int      `koanf:"concurrency"`
	// BulkConcurrency caps concurrent DNS queries in the in-process bulk
	// accelerator across all resolve jobs (default 256). Unlike Concurrency
	// (per-job native lookups) this is a process-wide ceiling for brute-force
	// batches.
	BulkConcurrency int `koanf:"bulk_concurrency"`
	// MaxRetries bounds retries per resolver (default 4). Lower it to speed up
	// brute-heavy runs where most candidates are NXDOMAIN.
	MaxRetries int `koanf:"max_retries"`
	// Timeout is the per-query DNS timeout (default 5s); a scan preset
	// overrides it at job time via the execution policy.
	Timeout time.Duration `koanf:"timeout"`
}

type LogConfig struct {
	Level  string `koanf:"level"`
	Format string `koanf:"format"`
}

// DatabaseConfig configures the single production PostgreSQL database. Either
// set the structured host/port/user/password/dbname fields (recommended, the
// DSN is generated) or provide a raw DSN. When DSN is non-empty it wins.
type DatabaseConfig struct {
	// DSN is an optional raw PostgreSQL connection string. Prefer the
	// structured fields below; this escape hatch is for advanced setups.
	// Example: postgres://xlens:secret@127.0.0.1:5432/xlens?sslmode=disable
	DSN string `koanf:"dsn"`
	// Host is the PostgreSQL server host (default 127.0.0.1).
	Host string `koanf:"host"`
	// Port is the PostgreSQL server port (default 5432).
	Port int `koanf:"port"`
	// User is the login role.
	User string `koanf:"user"`
	// Password is the login password; special characters are URL-escaped
	// automatically when the DSN is generated.
	Password string `koanf:"password"`
	// DBName is the database name.
	DBName string `koanf:"dbname"`
	// SSLMode is the libpq sslmode (default "disable"; use "require" or
	// "verify-full" for remote/TLS connections).
	SSLMode string `koanf:"sslmode"`
	// MaxOpenConns bounds the shared database/sql pool (default 16).
	MaxOpenConns int `koanf:"max_open_conns"`
	// MaxIdleConns keeps warm connections for the workers/scheduler (default 8).
	MaxIdleConns int `koanf:"max_idle_conns"`
	// ConnMaxLifetime recycles connections so server-side failover is honored
	// (default 30m).
	ConnMaxLifetime time.Duration `koanf:"conn_max_lifetime"`
}

// Configured reports whether the operator has supplied any database
// connection detail (raw DSN or structured endpoint).
func (d DatabaseConfig) Configured() bool {
	return strings.TrimSpace(d.DSN) != "" ||
		strings.TrimSpace(d.Host) != "" ||
		strings.TrimSpace(d.User) != "" ||
		strings.TrimSpace(d.DBName) != "" ||
		d.Password != ""
}

// ConnectionString returns the raw DSN when set, otherwise builds a
// postgres:// URL from the structured fields. It returns "" when no connection
// detail is configured (e.g. `version`/`usage`).
func (d DatabaseConfig) ConnectionString() string {
	if raw := strings.TrimSpace(d.DSN); raw != "" {
		return raw
	}
	if !d.Configured() {
		return ""
	}
	host := strings.TrimSpace(d.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	port := d.Port
	if port == 0 {
		port = 5432
	}
	sslmode := strings.TrimSpace(d.SSLMode)
	if sslmode == "" {
		sslmode = "disable"
	}
	u := url.URL{
		Scheme: "postgres",
		Host:   net.JoinHostPort(host, strconv.Itoa(port)),
		Path:   "/" + strings.TrimPrefix(d.DBName, "/"),
	}
	if d.Password != "" {
		u.User = url.UserPassword(d.User, d.Password)
	} else if d.User != "" {
		u.User = url.User(d.User)
	}
	q := u.Query()
	q.Set("sslmode", sslmode)
	u.RawQuery = q.Encode()
	return u.String()
}

type EngineConfig struct {
	DefaultConcurrency int                         `koanf:"default_concurrency"`
	DefaultTimeout     time.Duration               `koanf:"default_timeout"`
	DefaultMaxAttempts int                         `koanf:"default_max_attempts"`
	Capabilities       map[string]CapabilityConfig `koanf:"capabilities"`
	Rate               RateConfig                  `koanf:"rate"`
}

// RateConfig holds the platform-wide (cross-scan) rate ceilings enforced on top
// of per-scan policy. See architecture §7.
type RateConfig struct {
	GlobalQPS   float64 `koanf:"global_qps"`
	GlobalPPS   int     `koanf:"global_pps"`
	PerGroupQPS float64 `koanf:"per_group_qps"`
	PerGroupPPS int     `koanf:"per_group_pps"`
	PerHostQPS  float64 `koanf:"per_host_qps"`
	PerHostPPS  int     `koanf:"per_host_pps"`
}

// PolicyConfig holds scan-policy platform defaults.
type PolicyConfig struct {
	DefaultPreset string `koanf:"default_preset"`
}

type CapabilityConfig struct {
	Concurrency int           `koanf:"concurrency"`
	Timeout     time.Duration `koanf:"timeout"`
	MaxAttempts int           `koanf:"max_attempts"`
}

func defaults() map[string]any {
	return map[string]any{
		"listen":                              "127.0.0.1:8080",
		"data_dir":                            "", // empty = executable-side ./{config,data,logs,cache}
		"log.level":                           "info",
		"log.format":                          "text",
		"database.dsn":                        "",
		"database.host":                       "",
		"database.port":                       5432,
		"database.user":                       "",
		"database.password":                   "",
		"database.dbname":                     "",
		"database.sslmode":                    "disable",
		"database.max_open_conns":             16,
		"database.max_idle_conns":             8,
		"database.conn_max_lifetime":          30 * time.Minute,
		"events.retention_days":               30,
		"engine.default_concurrency":          8,
		"engine.default_timeout":              15 * time.Minute,
		"engine.default_max_attempts":         3,
		"engine.rate.global_qps":              0,
		"engine.rate.global_pps":              0,
		"engine.rate.per_group_qps":           0,
		"engine.rate.per_group_pps":           0,
		"engine.rate.per_host_qps":            0,
		"engine.rate.per_host_pps":            0,
		"policy.default_preset":               "normal",
		"adapters.katana.known_files":         "all",
		"adapters.katana.form_extraction":     true,
		"adapters.katana.scrape_js_responses": true,
		"adapters.katana.jsluice":             false,
		"adapters.katana.automatic_form_fill": false,
		"adapters.katana.max_pages":           2000,
		"adapters.katana.max_results":         2000,
		"adapters.katana.max_body_bytes":      int64(8 << 20),
		// DNS resolution tuning. bulk_concurrency caps concurrent DNS queries
		// in the bulk accelerator across ALL resolve jobs; 256 is a safe
		// default for the China-first public resolver pool (plain UDP/53).
		// Raise it on fast links, lower it on constrained ones.
		"adapters.dnsx.concurrency":      16,
		"adapters.dnsx.bulk_concurrency": 256,
		"enrich.icp.enabled":             true,
		"enrich.icp.proxy":               "",
		"enrich.icp.proxies":             []string{},
		"enrich.icp.interval":            2700 * time.Millisecond,
		"enrich.icp.proxied_interval":    600 * time.Millisecond,
		"enrich.icp.timeout":             30 * time.Second,
		"enrich.icp.waf_cooldown":        5 * time.Minute,
		"enrich.icp.max_attempts":        8,
		"enrich.icp.use_local_ipv6":      false,
		// Passive subdomain sources are third-party APIs and are opt-in:
		// empty = skip passive enumeration. Free sources are rate-limited and
		// can dominate the subdomain stage, so users must name the sources
		// they actually want in config.yaml.
		"adapters.subfinder.sources": []string{},
		// nuclei templates must not reach private/loopback/link-local hosts by
		// default (audit P1-7); explicit opt-out via yaml.
		"adapters.nuclei.restrict_local_network": true,
		"auth.jwt_secret":                        "",
		"auth.access_ttl":                        2 * time.Hour,
		"auth.refresh_ttl":                       7 * 24 * time.Hour,
	}
}

func Load(path string) (*Config, error) {
	k := koanf.NewWithConf(koanf.Conf{Delim: "."})
	if err := k.Load(confmap.Provider(defaults(), "."), nil); err != nil {
		return nil, fmt.Errorf("load defaults: %w", err)
	}
	if path != "" {
		if err := k.Load(file.Provider(path), yaml.Parser()); err != nil {
			return nil, fmt.Errorf("load %s: %w", path, err)
		}
	}
	var c Config
	if err := k.Unmarshal("", &c); err != nil {
		return nil, fmt.Errorf("unmarshal: %w", err)
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Config) validate() error {
	if c.Listen == "" {
		return fmt.Errorf("listen is empty")
	}
	// The database may be unconfigured for `version`/`usage`; operational
	// modes reject it with a clear message before connecting.
	if c.Database.MaxOpenConns < 0 {
		return fmt.Errorf("database.max_open_conns must be >= 0")
	}
	if c.Database.MaxIdleConns < 0 {
		return fmt.Errorf("database.max_idle_conns must be >= 0")
	}
	if c.Database.ConnMaxLifetime < 0 {
		return fmt.Errorf("database.conn_max_lifetime must be >= 0")
	}
	if c.Events.RetentionDays < 0 {
		return fmt.Errorf("events.retention_days must be >= 0")
	}
	if c.Engine.DefaultConcurrency < 1 {
		return fmt.Errorf("engine.default_concurrency must be >= 1")
	}
	if c.Engine.DefaultMaxAttempts < 1 {
		return fmt.Errorf("engine.default_max_attempts must be >= 1")
	}
	if c.Policy.DefaultPreset == "" {
		return fmt.Errorf("policy.default_preset is empty")
	}
	if r := c.Engine.Rate; r.GlobalQPS < 0 || r.GlobalPPS < 0 || r.PerGroupQPS < 0 || r.PerGroupPPS < 0 || r.PerHostQPS < 0 || r.PerHostPPS < 0 {
		return fmt.Errorf("engine.rate values must be >= 0")
	}
	for name, cc := range c.Engine.Capabilities {
		if cc.Concurrency < 0 {
			return fmt.Errorf("engine.capabilities.%s.concurrency must be >= 0", name)
		}
	}
	return nil
}

func (e *EngineConfig) For(capability string) CapabilityConfig {
	if cc, ok := e.Capabilities[capability]; ok {
		if cc.Concurrency == 0 {
			cc.Concurrency = e.DefaultConcurrency
		}
		if cc.Timeout == 0 {
			cc.Timeout = e.DefaultTimeout
		}
		if cc.MaxAttempts == 0 {
			cc.MaxAttempts = e.DefaultMaxAttempts
		}
		return cc
	}
	return CapabilityConfig{
		Concurrency: e.DefaultConcurrency,
		Timeout:     e.DefaultTimeout,
		MaxAttempts: e.DefaultMaxAttempts,
	}
}
