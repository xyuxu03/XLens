package config

import (
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/confmap"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	koanf "github.com/knadh/koanf/v2"

	"github.com/xyuxu/xlens/internal/netx"
)

type Config struct {
	Listen   string         `koanf:"listen"`
	Token    string         `koanf:"token"`
	DataDir  string         `koanf:"data_dir"`
	Log      LogConfig      `koanf:"log"`
	Database DatabaseConfig `koanf:"database"`
	Events   EventsConfig   `koanf:"events"`
	Proxy    ProxyConfig    `koanf:"proxy"`
	Engine   EngineConfig   `koanf:"engine"`
	Policy   PolicyConfig   `koanf:"policy"`
	Auth     AuthConfig     `koanf:"auth"`
	Adapters AdaptersConfig `koanf:"adapters"`
	OOB      OOBConfig      `koanf:"oob"`
	Notify   NotifyConfig   `koanf:"notify"`
}

// NotifyConfig configures outbound notifications (M11). ConsoleURL is the
// console base used to build scan links in messages (empty = no link).
type NotifyConfig struct {
	ConsoleURL string `koanf:"console_url"`
}

// ProxyConfig holds the platform-wide outbound proxy (ADR 0008). Projects
// opt in per-scan via egress_policy.use_proxy; the engines that can honor a
// proxy carry it in their per-job query (see ADR for the capability matrix).
type ProxyConfig struct {
	// URL is the proxy address: http://, https:// or socks5:// (empty =
	// direct egress).
	URL string `koanf:"url"`
	// Capture gates the embedded traffic-capture proxy (ADR 0012): a MITM
	// forward proxy (proxify) capturing live traffic into the project's
	// endpoint table. Defaults keep it off.
	CaptureEnabled bool `koanf:"capture_enabled"`
	// CaptureListen is the capture proxy bind address (loopback default —
	// the proxy itself has no authentication).
	CaptureListen string `koanf:"capture_listen"`
	// CaptureProject is the attribution project (id or public seq) for
	// captured endpoints; required when capture is enabled.
	CaptureProject string `koanf:"capture_project"`
}

// EventsConfig holds scan_event retention. Events are diagnostic/replay
// data; retention bounds table growth in the embedded SQLite file (ADR 0007).
type EventsConfig struct {
	// RetentionDays deletes scan events older than N days (boot + every 6h);
	// 0 keeps events forever.
	RetentionDays int `koanf:"retention_days"`
}

// AuthConfig holds the account-system settings. The static token always
// stays valid as the master/agent credential.
type AuthConfig struct {
	// JWTSecret signs session tokens. When empty, a random secret is
	// generated once and persisted to <data_dir>/auth-secret.
	JWTSecret string `koanf:"jwt_secret"`
	// AccessTTL is the access token lifetime (default 2h).
	AccessTTL time.Duration `koanf:"access_ttl"`
	// RefreshTTL is the refresh token lifetime (default 168h = 7d).
	RefreshTTL time.Duration `koanf:"refresh_ttl"`
}

type OOBConfig struct {
	Enabled      bool          `koanf:"enabled"`
	ServerURL    string        `koanf:"server_url"`
	Token        string        `koanf:"token"`
	PollInterval time.Duration `koanf:"poll_interval"`
	SessionTTL   time.Duration `koanf:"session_ttl"`
}

type AdaptersConfig struct {
	Subfinder SubfinderConfig `koanf:"subfinder"`
	DNSX      DNSXConfig      `koanf:"dnsx"`
	Nuclei    NucleiConfig    `koanf:"nuclei"`
	Katana    KatanaConfig    `koanf:"katana"`
	Naabu     NaabuConfig     `koanf:"naabu"`
	Brute     BruteConfig     `koanf:"brute"`
	Ffuf      FfufConfig      `koanf:"ffuf"`
}

// BruteConfig controls the active subdomain bruteforce wordlist: empty path
// = the embedded curated set (discovery.DefaultBruteWords).
type BruteConfig struct {
	Wordlist string `koanf:"wordlist"`
	// MassdnsPath gates the optional external massdns accelerator for bulk
	// resolve (ADR 0012): "" = native dnsx path only (default).
	MassdnsPath string `koanf:"massdns_path"`
}

// FfufConfig gates the optional ffuf directory/content fuzzer (exec binary
// approach, mirroring massdns). Empty binary_path = the fuzz capability is
// dropped from the exec map at boot (the web/full strategies' optional fuzz
// stage no-ops). Operators install ffuf and point this at the binary.
type FfufConfig struct {
	BinaryPath string `koanf:"binary_path"`
	// Wordlist is a file path to a custom wordlist; empty = the embedded
	// common-paths default (~250 entries: admin/config/api/docs/backup...).
	Wordlist string `koanf:"wordlist"`
	// Extensions appended to candidates (e.g. ".php,.bak"); empty = none.
	Extensions string `koanf:"extensions"`
	// Threads per root (ffuf -t). 0 = 40 (ffuf's sane default for remote).
	Threads int `koanf:"threads"`
	// MaxTime per root (ffuf -maxtime). 0 = 30s.
	Timeout time.Duration `koanf:"timeout"`
}

type NucleiConfig struct {
	TemplateDirs         []string      `koanf:"template_dirs"`
	Severities           string        `koanf:"severities"`
	Tags                 []string      `koanf:"tags"`
	TemplateThreads      int           `koanf:"template_threads"`
	HostThreads          int           `koanf:"host_threads"`
	Timeout              time.Duration `koanf:"timeout"`
	RestrictLocalNetwork bool          `koanf:"restrict_local_network"`
	// UserTemplateDir is an optional external template directory scanned at
	// boot and merged into the nuclei engine pool. Empty = the default
	// convention path <data>/resources/nuclei-templates/. nuclei loads
	// templates recursively, so a full nuclei-templates checkout (with its
	// http/ dns/ dast/ ... subdirs) works as-is — no flattening needed.
	UserTemplateDir string `koanf:"user_template_dir"`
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
	// Headless routes crawling through the browser engine (JS rendering
	// for SPA targets). Default off: requires a local Chrome/Chromium;
	// the adapter falls back to the standard crawler with a Warn when the
	// browser is missing (批次 A2).
	Headless bool `koanf:"headless"`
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
	ProviderConfig string   `koanf:"provider_config"`
	Sources        []string `koanf:"sources"`
	ExcludeSources []string `koanf:"exclude_sources"`
}

type DNSXConfig struct {
	Resolvers   []string `koanf:"resolvers"`
	Concurrency int      `koanf:"concurrency"`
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

type DatabaseConfig struct {
	// Path is the SQLite database file. Empty resolves to <data dir>/xlens.db
	// at boot (ADR 0007: embedded SQLite is the single storage engine).
	Path string `koanf:"path"`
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
		"token":                               "",
		"data_dir":                            "", // empty = executable-side ./{config,data,logs,cache}
		"log.level":                           "info",
		"log.format":                          "text",
		"database.path":                       "",
		"events.retention_days":               30,
		"proxy.url":                           "",
		"proxy.capture_enabled":               false,
		"proxy.capture_listen":                "127.0.0.1:8888",
		"proxy.capture_project":               "",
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
	if err := k.Load(env.Provider("XLENS_", ".", func(s string) string {
		s = strings.TrimPrefix(s, "XLENS_")
		s = strings.ToLower(s)
		return strings.ReplaceAll(s, "__", ".")
	}), nil); err != nil {
		return nil, fmt.Errorf("load env: %w", err)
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
	// database.path may be empty: boot resolves it to <data>/xlens.db.
	if c.Events.RetentionDays < 0 {
		return fmt.Errorf("events.retention_days must be >= 0")
	}
	if err := netx.Validate(c.Proxy.URL); err != nil {
		return fmt.Errorf("proxy.url: %w", err)
	}
	if c.Proxy.CaptureEnabled {
		if c.Proxy.CaptureListen == "" {
			return fmt.Errorf("proxy.capture_listen is empty (capture enabled)")
		}
		if _, _, err := net.SplitHostPort(c.Proxy.CaptureListen); err != nil {
			return fmt.Errorf("proxy.capture_listen: %w", err)
		}
		if strings.TrimSpace(c.Proxy.CaptureProject) == "" {
			return fmt.Errorf("proxy.capture_project is required when proxy.capture_enabled is true")
		}
	}
	if p := c.Adapters.Brute.MassdnsPath; p != "" {
		if fi, err := os.Stat(p); err != nil || fi.IsDir() || fi.Mode()&0o111 == 0 {
			return fmt.Errorf("adapters.brute.massdns_path: not an executable file: %s", p)
		}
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
