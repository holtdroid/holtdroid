package api

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"time"

	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/config"
	"github.com/holtdroid/holtdroid/internal/contract/sshgw"
	"github.com/holtdroid/holtdroid/internal/db"
	"github.com/holtdroid/holtdroid/internal/geoip"
	"github.com/holtdroid/holtdroid/internal/rules"
	"github.com/holtdroid/holtdroid/internal/source"
	"github.com/holtdroid/holtdroid/secrets"
	"github.com/holtdroid/holtdroid/storage"
)

type Endpoint struct {
	Name string
	URL  string
	// Token is sent as a bearer token to the provider and its agent proxy.
	Token secrets.Ref
	// CA is a PEM certificate the provider's TLS certificate must chain to,
	// instead of the system roots.
	CA secrets.Ref
	// InternalURL replaces the api's internalURL in the URLs this
	// provider's agents fetch, for agents that reach the api another way.
	InternalURL string
	// Relay has the api connect to the provider and carry its agents'
	// internal requests over that connection; InternalURL then names the
	// provider's relay listener as the agents see it.
	Relay bool
}

type SessionsConfig struct {
	IdleTimeout   time.Duration
	MaxTTL        time.Duration
	MaxPerUser    int
	ReapInterval  time.Duration
	FlushInterval time.Duration
}

type CacheConfig struct {
	MaxSize  config.ByteSize
	Warm     int
	Metadata storage.Config
}

type UploadsConfig struct {
	Enabled      bool
	Source       string
	Prefix       string
	MaxSize      config.ByteSize
	TemporaryTTL time.Duration
}

type DownloadsConfig struct {
	AdminOnly bool
}

type SSHConfig struct {
	Enabled                 bool
	GatewayURL              string
	PublicHost              string
	PublicPort              int
	AllowADB                bool
	AllowReverse            bool
	MaxTunnelsPerConnection int
	CAKey                   secrets.Ref
	CodeTTL                 time.Duration
	CertificateTTL          time.Duration
	RefreshTTL              time.Duration
	ClientDir               string
	InsecureTLS             bool
}

// DevToolsConfig is where the portal fetches the DevTools frontend from and
// where it archives crawled revisions; an empty Frontend leaves the
// frontend to the session's agent, an empty Storage uses the api's storage.
type AppsConfig struct {
	Storage storage.Config
}

type DevToolsConfig struct {
	Frontend string
	Storage  storage.Config
}

type AppDataConfig struct {
	Enabled      bool
	Storage      storage.Config
	Keep         int
	MaxAge       time.Duration
	Cache        bool
	MaxCacheSize config.ByteSize
	MaxSize      config.ByteSize
	Export       bool
	Timeout      time.Duration
}

// Recording modes: every session is recorded and the recording can't be
// stopped; sessions are recorded unless the launch says no; or only when asked.
const (
	RecordAlways = "always"
	RecordAuto   = "auto"
	RecordManual = "manual"
)

// RecordingsConfig controls server-side session recordings (decision #96).
type RecordingsConfig struct {
	Enabled       bool
	Storage       storage.Config
	Mode          string
	MaxAge        time.Duration
	Quota         config.ByteSize
	Share         bool
	MaxFileSize   config.ByteSize
	SweepInterval time.Duration
	MinDuration   time.Duration
	Stream        contract.RecordingStream
}

// PixelPerfectConfig controls the reference images compared with the screen
// (decision #106).
type PixelPerfectConfig struct {
	Enabled       bool
	Storage       storage.Config
	Quota         config.ByteSize
	MaxAge        time.Duration
	MaxFileSize   config.ByteSize
	SweepInterval time.Duration
}

// MediaConfig is the media library: users' audio and video files that a
// session's microphone plays (decision #146).
type MediaConfig struct {
	Enabled     bool
	Storage     storage.Config
	Quota       config.ByteSize
	MaxFileSize config.ByteSize
}

// ADBConfig controls the browser's ADB connection to sessions (the portal's
// logcat, files, terminal and app tools).
type ADBConfig struct {
	Browser   bool
	OwnerOnly bool
}

// MCPConfig controls the Model Context Protocol server at /api/v1/mcp
// (decision #205). On by default.
type MCPConfig struct {
	Enabled        bool
	AllowEval      bool
	AllowFrida     bool
	AllowADB       bool
	MaxOutputBytes int
}

type Config struct {
	Listen         string
	InternalListen string
	PublicURL      string
	InternalURL    string
	Auth           auth.Config
	Sessions       SessionsConfig
	Storage        storage.Config
	Database       db.Config
	Cache          CacheConfig
	SSH            SSHConfig
	ADB            ADBConfig
	Uploads        UploadsConfig
	Downloads      DownloadsConfig
	AppData        AppDataConfig
	Recordings     RecordingsConfig
	PixelPerfect   PixelPerfectConfig
	Media          MediaConfig
	DevTools       DevToolsConfig
	Apps           AppsConfig
	WebView        WebViewConfig
	Map            MapConfig
	Routing        RoutingConfig
	WebDriver      WebDriverConfig
	Scripts        ScriptsConfig
	MCP            MCPConfig
	GeoIP          geoip.Config
	Sources        []source.Config
	Providers      []Endpoint
}

func DefaultConfig() Config {
	return Config{
		Listen:         ":8080",
		InternalListen: ":8081",
		InternalURL:    "http://localhost:8081",
		DevTools:       DevToolsConfig{Frontend: "https://chrome-devtools-frontend.appspot.com/serve_rev/"},
		Auth:           auth.DefaultConfig(),
		Sessions: SessionsConfig{
			IdleTimeout:   30 * time.Minute,
			MaxTTL:        8 * time.Hour,
			ReapInterval:  30 * time.Second,
			FlushInterval: 30 * time.Second,
		},
		Storage:  storage.DefaultConfig(),
		Database: db.DefaultConfig(),
		Cache:    CacheConfig{MaxSize: 20 << 30, Warm: 10},
		SSH: SSHConfig{
			PublicPort: 2222, AllowADB: true, AllowReverse: true, MaxTunnelsPerConnection: 32,
			CodeTTL: 10 * time.Minute, CertificateTTL: 15 * time.Minute, RefreshTTL: 30 * 24 * time.Hour,
			ClientDir: "/usr/share/holtdroid/connect",
		},
		ADB:     ADBConfig{Browser: true, OwnerOnly: true},
		Uploads: UploadsConfig{Enabled: true, Prefix: "uploads", MaxSize: 1 << 30, TemporaryTTL: 7 * 24 * time.Hour},
		AppData: AppDataConfig{
			Keep: 6, MaxAge: 7 * 24 * time.Hour, MaxCacheSize: 256 << 20, MaxSize: 1 << 30, Export: true, Timeout: 5 * time.Minute,
		},
		Recordings: RecordingsConfig{
			Mode: RecordAlways, MaxAge: 7 * 24 * time.Hour, Share: true, MaxFileSize: 64 << 20, SweepInterval: 10 * time.Minute,
			MinDuration: 20 * time.Second, Stream: contract.RecordingStream{MaxSize: 1024, MaxFPS: 15, BitRate: 1_000_000},
		},
		PixelPerfect: PixelPerfectConfig{
			Enabled: true, Quota: 1 << 30, MaxAge: 30 * 24 * time.Hour, MaxFileSize: 25 << 20, SweepInterval: time.Hour,
		},
		Media:     MediaConfig{Enabled: true, Quota: 5 << 30, MaxFileSize: 1 << 30},
		Map:       MapConfig{URL: "https://tiles.openfreemap.org", Style: "styles/liberty", DarkStyle: "styles/dark"},
		Routing:   RoutingConfig{URL: "https://valhalla1.openstreetmap.de"},
		WebDriver: defaultWebDriverConfig(),
		Scripts:   ScriptsConfig{Enabled: true},
		WebView:   WebViewConfig{BuiltIn: true},
		MCP:       MCPConfig{Enabled: true, AllowEval: true, AllowFrida: true, AllowADB: true, MaxOutputBytes: 24 << 10},
		GeoIP: geoip.Config{
			Country: "/usr/share/holtdroid/geoip/dbip-country-lite.mmdb",
			ASN:     "/usr/share/holtdroid/geoip/dbip-asn-lite.mmdb",
		},
		Sources: []source.Config{{
			Name:       "local",
			Type:       "filesystem",
			Filesystem: storage.FilesystemConfig{Dir: "/var/lib/holtdroid/apks"},
		}},
	}
}

var sourceName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// UploadSource is the source uploads go to: uploads.source or the first one.
func (c Config) UploadSource() string {
	if !c.Uploads.Enabled {
		return ""
	}
	if c.Uploads.Source != "" {
		return c.Uploads.Source
	}
	if len(c.Sources) > 0 {
		return c.Sources[0].Name
	}
	return ""
}

func (c Config) Validate() error {
	var errs []error
	if c.InternalURL == "" {
		errs = append(errs, errors.New("internalURL is required"))
	}
	if c.Sessions.IdleTimeout <= 0 || c.Sessions.MaxTTL <= 0 || c.Sessions.ReapInterval <= 0 || c.Sessions.FlushInterval <= 0 {
		errs = append(errs, errors.New("sessions durations must be positive"))
	}
	if c.SSH.Enabled {
		if u, err := url.Parse(c.SSH.GatewayURL); err != nil || u.Host == "" {
			errs = append(errs, errors.New("ssh.gatewayURL must be an absolute URL"))
		}
		if c.SSH.PublicPort < 1 || c.SSH.PublicPort > 65535 {
			errs = append(errs, errors.New("ssh.publicPort must be a TCP port"))
		}
		if c.SSH.CodeTTL <= 0 || c.SSH.CertificateTTL <= 0 || c.SSH.RefreshTTL <= 0 {
			errs = append(errs, errors.New("ssh.codeTTL, ssh.certificateTTL and ssh.refreshTTL must be positive"))
		}
	}
	sources := map[string]source.Config{}
	for _, sc := range c.Sources {
		if !sourceName.MatchString(sc.Name) {
			errs = append(errs, fmt.Errorf("source name %q must be lowercase letters, digits, - or _", sc.Name))
		}
		if _, dup := sources[sc.Name]; dup {
			errs = append(errs, fmt.Errorf("duplicate source name %q", sc.Name))
		}
		sources[sc.Name] = sc
		if sc.PollInterval < 0 {
			errs = append(errs, fmt.Errorf("source %q: pollInterval must not be negative", sc.Name))
		}
		if _, err := rules.Parse(sc.Include); err != nil {
			errs = append(errs, fmt.Errorf("source %q: include: %w", sc.Name, err))
		}
	}
	if c.Uploads.Enabled {
		up, ok := sources[c.UploadSource()]
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("uploads.source %q is not a configured source", c.UploadSource()))
		case up.ReadOnly:
			errs = append(errs, fmt.Errorf("uploads.source %q is read-only", up.Name))
		case len(up.Include) > 0:
			errs = append(errs, fmt.Errorf("uploads.source %q has include rules; uploads could land outside them", up.Name))
		}
		if c.Uploads.MaxSize == 0 {
			errs = append(errs, errors.New("uploads.maxSize must be positive"))
		}
		if c.Uploads.TemporaryTTL <= 0 {
			errs = append(errs, errors.New("uploads.temporaryTTL must be positive"))
		}
	}
	if c.AppData.Enabled {
		if c.AppData.Keep < 0 || c.AppData.MaxAge < 0 {
			errs = append(errs, errors.New("appData.keep and appData.maxAge must not be negative"))
		}
		if c.AppData.Timeout <= 0 {
			errs = append(errs, errors.New("appData.timeout must be positive"))
		}
	}
	if c.Map.URL != "" {
		if u, err := url.Parse(c.Map.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, errors.New("map.url must be an absolute http(s) URL"))
		}
		if c.Map.Style == "" {
			errs = append(errs, errors.New("map.style is required with map.url"))
		}
	}
	if c.Recordings.Enabled {
		if !slices.Contains([]string{RecordAlways, RecordAuto, RecordManual}, c.Recordings.Mode) {
			errs = append(errs, fmt.Errorf("recordings.mode must be %s, %s or %s", RecordAlways, RecordAuto, RecordManual))
		}
		if c.Recordings.MaxAge < 0 || c.Recordings.MinDuration < 0 {
			errs = append(errs, errors.New("recordings.maxAge and recordings.minDuration must not be negative"))
		}
		if c.Recordings.MaxFileSize == 0 || c.Recordings.SweepInterval <= 0 {
			errs = append(errs, errors.New("recordings.maxFileSize and recordings.sweepInterval must be positive"))
		}
		if err := validRecordingStream(c.Recordings.Stream); err != nil {
			errs = append(errs, err)
		}
	}
	if c.PixelPerfect.Enabled {
		if c.PixelPerfect.MaxAge < 0 {
			errs = append(errs, errors.New("pixelPerfect.maxAge must not be negative"))
		}
		if c.PixelPerfect.MaxFileSize == 0 || c.PixelPerfect.SweepInterval <= 0 {
			errs = append(errs, errors.New("pixelPerfect.maxFileSize and pixelPerfect.sweepInterval must be positive"))
		}
	}
	if c.WebDriver.Enabled && c.WebDriver.StartTimeout <= 0 {
		errs = append(errs, errors.New("webdriver.startTimeout must be positive"))
	}
	if c.MCP.MaxOutputBytes < 0 {
		errs = append(errs, errors.New("mcp.maxOutputBytes must not be negative"))
	}
	if c.Routing.URL != "" {
		if u, err := url.Parse(c.Routing.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, errors.New("routing.url must be an absolute http(s) URL"))
		}
	}
	seen := map[string]bool{}
	for _, e := range c.Providers {
		if e.Name == "" || e.URL == "" {
			errs = append(errs, fmt.Errorf("provider %q needs name and url", e.Name))
		}
		if seen[e.Name] {
			errs = append(errs, fmt.Errorf("duplicate provider name %q", e.Name))
		}
		if e.Name+"-" == sshgw.HandlePrefix {
			errs = append(errs, errors.New(`provider name "user" is reserved for SSH`))
		}
		if e.InternalURL != "" {
			if u, err := url.Parse(e.InternalURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				errs = append(errs, fmt.Errorf("provider %q: internalURL must be an absolute http(s) URL", e.Name))
			}
		}
		if e.Relay && (e.InternalURL == "" || e.Token.IsZero()) {
			errs = append(errs, fmt.Errorf("provider %q: relay needs internalURL and token", e.Name))
		}
		seen[e.Name] = true
	}
	return errors.Join(errs...)
}

// validRecordingStream takes the bounds the agent puts on viewers' streams;
// 0 keeps the agent's own value.
func validRecordingStream(st contract.RecordingStream) error {
	out := func(v, lo, hi int) bool { return v != 0 && (v < lo || v > hi) }
	if out(st.MaxSize, 240, 4096) || out(st.MaxFPS, 1, 60) || out(st.BitRate, 100_000, 50_000_000) {
		return errors.New("recordings.stream: maxSize must be 240-4096, maxFps 1-60 and bitRate 100000-50000000, or 0 for the agent's own")
	}
	return nil
}
