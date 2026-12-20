package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/holtdroid/holtdroid/audit"
	"github.com/holtdroid/holtdroid/contract"
	"github.com/holtdroid/holtdroid/internal/auth"
	"github.com/holtdroid/holtdroid/internal/contract/sshgw"
	"github.com/holtdroid/holtdroid/internal/db"
	"github.com/holtdroid/holtdroid/internal/frontend"
	"github.com/holtdroid/holtdroid/internal/geoip"
	"github.com/holtdroid/holtdroid/internal/rules"
	"github.com/holtdroid/holtdroid/internal/source"
	"github.com/holtdroid/holtdroid/internal/users"
	"github.com/holtdroid/holtdroid/secrets"
	"github.com/holtdroid/holtdroid/storage"
	"github.com/holtdroid/holtdroid/telemetry"
)

type Server struct {
	cfg            Config
	auth           *auth.Authenticator
	secrets        *secrets.Registry
	store          storage.Store
	apps           storage.Store
	db             *db.DB
	users          *users.Service
	sources        map[string]*source.Source
	srcOrder       []string
	providers      map[string]contract.Provider
	agents         *agentURLs
	provOrder      []string
	cache          *Cache
	appData        *appDataStore
	recordings     *recordingStore
	references     *referenceStore
	media          *mediaStore
	webviews       *webviewCatalog
	activity       *activity
	warm           chan warmItem
	library        *library
	ui             fs.FS
	lookupHost     func(ctx context.Context, host string) ([]string, error)
	sshHTTP        *http.Client
	webdriverHTTP  *http.Client
	drivers        chromedrivers
	scripts        *scriptStore
	ca             *connectCA
	clients        connectClients
	audit          *audit.Logger
	launches       *launches
	queue          *launchQueue
	agentTransport http.RoundTripper
	internalURLs   map[string]string
	tunnelProxied  map[string]bool
	relays         []relayTarget
	frontend       *frontend.Cache
	tmpDir         string
	now            func() time.Time
	log            *slog.Logger
	geoip          *geoip.DB
}

type Option func(*Server)

func WithClock(now func() time.Time) Option { return func(s *Server) { s.now = now } }

func WithUI(ui fs.FS) Option { return func(s *Server) { s.ui = ui } }

func WithTempDir(dir string) Option { return func(s *Server) { s.tmpDir = dir } }

func WithSecrets(reg *secrets.Registry) Option { return func(s *Server) { s.secrets = reg } }

func WithStore(store storage.Store) Option { return func(s *Server) { s.store = store } }

func WithAudit(l *audit.Logger) Option { return func(s *Server) { s.audit = l } }

func WithProvider(name string, p contract.Provider) Option {
	return func(s *Server) {
		s.providers[name] = p
		s.provOrder = append(s.provOrder, name)
	}
}

func New(ctx context.Context, cfg Config, opts ...Option) (*Server, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	s := &Server{
		cfg:            cfg,
		sources:        map[string]*source.Source{},
		providers:      map[string]contract.Provider{},
		warm:           make(chan warmItem, 256),
		library:        newLibrary(),
		now:            time.Now,
		lookupHost:     net.DefaultResolver.LookupHost,
		sshHTTP:        &http.Client{Timeout: 10 * time.Second, Transport: telemetry.Transport(nil)},
		webdriverHTTP:  &http.Client{Timeout: 2 * time.Minute, Transport: telemetry.Transport(nil)},
		launches:       newLaunches(),
		queue:          newLaunchQueue(2 * time.Second),
		agentTransport: telemetry.Transport(nil),
		tmpDir:         os.TempDir(),
		log:            slog.Default().With("component", "api"),
	}
	s.agents = newAgentURLs(5*time.Second, func() time.Time { return s.now() })
	geo, geoErr := geoip.Open(cfg.GeoIP)
	if geoErr != nil {
		return nil, geoErr
	}
	s.geoip = geo
	if country, asn := geo.Missing(); country || asn {
		s.log.Info("an IP geolocation database is missing: the Routes tab lacks countries or networks", "countryMissing", country, "asnMissing", asn)
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.secrets == nil {
		s.secrets = secrets.NewRegistry()
	}
	if err := s.connectProviders(ctx); err != nil {
		return nil, err
	}
	for _, sc := range cfg.Sources {
		store, err := storage.New(ctx, sc.Storage(), s.secrets)
		if err != nil {
			return nil, fmt.Errorf("source %q: %w", sc.Name, err)
		}
		include, err := rules.Parse(sc.Include)
		if err != nil {
			return nil, fmt.Errorf("source %q: include: %w", sc.Name, err)
		}
		s.sources[sc.Name] = source.New(store, sc.ReadOnly, include)
		s.srcOrder = append(s.srcOrder, sc.Name)
	}
	var err error
	if s.auth, err = auth.New(ctx, cfg.Auth, s.secrets, cfg.PublicURL); err != nil {
		return nil, err
	}
	if s.store == nil {
		if s.store, err = storage.New(ctx, cfg.Storage, s.secrets); err != nil {
			return nil, err
		}
	}
	s.apps = s.store
	if cfg.Apps.Storage.Type != "" {
		if s.apps, err = storage.New(ctx, cfg.Apps.Storage, s.secrets); err != nil {
			return nil, fmt.Errorf("apps.storage: %w", err)
		}
	}
	if s.db, err = db.Open(ctx, cfg.Database, s.secrets); err != nil {
		return nil, err
	}
	if cfg.Auth.Mode == auth.ModeUsers {
		if cfg.Database.Type != "sqlite" {
			s.log.Warn("auth.mode is users but the database is in memory: users are lost on every restart")
		}
		if s.users, err = users.New(s.db, cfg.Auth.Users, s.now); err != nil {
			return nil, err
		}
		s.auth.Directory = s.users
		if n, err := s.db.CountAdmins(ctx); err != nil {
			return nil, err
		} else if n == 0 && len(cfg.Auth.Users.Admins) == 0 {
			s.log.Warn("no admin yet: list your email in auth.users.admins and sign in to become one")
		}
	}
	if cfg.AppData.Enabled {
		s.appData = &appDataStore{store: s.store, prefix: appDataPrefix}
		if cfg.AppData.Storage.Type != "" {
			store, err := storage.New(ctx, cfg.AppData.Storage, s.secrets)
			if err != nil {
				return nil, fmt.Errorf("appData.storage: %w", err)
			}
			s.appData = &appDataStore{store: store}
		}
	}
	if cfg.Recordings.Enabled {
		s.recordings = newRecordingStore(s.store, recordingsPrefix)
		if cfg.Recordings.Storage.Type != "" {
			store, err := storage.New(ctx, cfg.Recordings.Storage, s.secrets)
			if err != nil {
				return nil, fmt.Errorf("recordings.storage: %w", err)
			}
			s.recordings = newRecordingStore(store, "")
		}
	}
	if cfg.PixelPerfect.Enabled {
		s.references = &referenceStore{store: s.store, prefix: referencesPrefix}
		if cfg.PixelPerfect.Storage.Type != "" {
			store, err := storage.New(ctx, cfg.PixelPerfect.Storage, s.secrets)
			if err != nil {
				return nil, fmt.Errorf("pixelPerfect.storage: %w", err)
			}
			s.references = &referenceStore{store: store}
		}
	}
	if cfg.Media.Enabled {
		s.media = &mediaStore{store: s.store, prefix: mediaPrefix}
		if cfg.Media.Storage.Type != "" {
			store, err := storage.New(ctx, cfg.Media.Storage, s.secrets)
			if err != nil {
				return nil, fmt.Errorf("media.storage: %w", err)
			}
			s.media = &mediaStore{store: store}
		}
	}
	if cfg.Scripts.Enabled {
		s.scripts = &scriptStore{store: s.store, prefix: scriptsPrefix}
		if cfg.Scripts.Storage.Type != "" {
			store, err := storage.New(ctx, cfg.Scripts.Storage, s.secrets)
			if err != nil {
				return nil, fmt.Errorf("scripts.storage: %w", err)
			}
			s.scripts = &scriptStore{store: store}
		}
	}
	if s.webviews, err = newWebViewCatalog(ctx, cfg.WebView, s); err != nil {
		return nil, err
	}
	if cfg.SSH.Enabled {
		if s.ca, err = newConnectCA(ctx, s); err != nil {
			return nil, err
		}
	}
	if s.ca != nil || s.users != nil {
		s.auth.Bearer = s.tokenIdentity
	}
	s.auth.OnSignIn = s.signedIn
	s.auth.OnSignUp = func(ctx context.Context, provider string, id auth.Identity) {
		s.emit(ctx, audit.Event{Action: audit.UserSignUp, Actor: id.User, Details: map[string]string{"email": id.Email, "provider": provider}})
	}
	s.auth.OnLink = func(ctx context.Context, provider, user string, err error) {
		s.emitResult(ctx, audit.Event{Action: audit.IdentityConnect, Actor: user, Details: map[string]string{"user": user, "provider": provider}}, err)
	}
	s.activity = newActivity(s.now)
	s.cache = NewCache(s.store, int64(cfg.Cache.MaxSize), s.openArtifact, s.openIcon)
	if cfg.Cache.Metadata.Type != "" {
		meta, err := storage.New(ctx, cfg.Cache.Metadata, s.secrets)
		if err != nil {
			return nil, fmt.Errorf("cache.metadata: %w", err)
		}
		s.cache.WithMetadata(meta)
	}
	if cfg.DevTools.Frontend != "" {
		store := s.store
		if cfg.DevTools.Storage.Type != "" {
			if store, err = storage.New(ctx, cfg.DevTools.Storage, s.secrets); err != nil {
				return nil, fmt.Errorf("devTools.storage: %w", err)
			}
		}
		s.frontend = frontend.New(cfg.DevTools.Frontend, filepath.Join(s.tmpDir, "holtdroid", "devtools-frontend"), store, s.log)
	}
	return s, nil
}

func (s *Server) Close() error { return s.db.Close() }

// emit sends an audit event, filling the actor from the request, and keeps
// session events in the database.
func (s *Server) emit(ctx context.Context, ev audit.Event) {
	if who, ok := auth.FromContext(ctx); ok && ev.Actor == "" {
		ev.Actor, ev.Admin = who.User, who.Admin
	}
	if ev.Time.IsZero() {
		ev.Time = s.now()
	}
	if ev.Result == "" {
		ev.Result = audit.OK
	}
	s.audit.Emit(ctx, ev)
	if ev.Session == "" {
		return
	}
	err := s.db.AddSessionEvent(ctx, db.AddSessionEventParams{
		At: ev.Time, Provider: ev.Provider, SessionID: ev.Session, Action: string(ev.Action), Result: string(ev.Result),
		Actor: ev.Actor, Artifact: ev.Artifact, Reason: ev.Reason, Package: ev.Details["package"],
	})
	if err != nil {
		s.log.Warn("could not record session event", "provider", ev.Provider, "session", ev.Session, "action", ev.Action, "err", err)
	}
}

// outcome maps an error to an audit result and reason.
func outcome(err error) (audit.Result, string) {
	switch {
	case err == nil:
		return audit.OK, ""
	case errors.Is(err, errForbidden), errors.Is(err, auth.ErrForbidden), errors.Is(err, auth.ErrBadPassword):
		return audit.Denied, err.Error()
	}
	var he huma.StatusError
	if errors.As(err, &he) && (he.GetStatus() == http.StatusForbidden || he.GetStatus() == http.StatusUnauthorized) {
		return audit.Denied, err.Error()
	}
	return audit.Failed, err.Error()
}

func (s *Server) emitResult(ctx context.Context, ev audit.Event, err error) {
	ev.Result, ev.Reason = outcome(err)
	s.emit(ctx, ev)
}

// requested names the artifact a request refers to by its source and
// encoded id, for audit events of requests that failed before resolving it.
func requested(source, encoded string) string {
	if key, err := decodeID(encoded); err == nil {
		return source + "/" + key
	}
	return source + "/" + encoded
}

func (s *Server) signedIn(ctx context.Context, method string, id auth.Identity, err error) {
	s.emitResult(ctx, audit.Event{Action: audit.SignIn, Actor: id.User, Admin: id.Admin, Details: map[string]string{"method": method}}, err)
}

func (s *Server) source(name string) (*source.Source, error) {
	src, ok := s.sources[name]
	if !ok {
		return nil, fmt.Errorf("%w: source %q", contract.ErrNotFound, name)
	}
	return src, nil
}

func (s *Server) openArtifact(ctx context.Context, name, id string) (io.ReadCloser, error) {
	src, err := s.source(name)
	if err != nil {
		return nil, err
	}
	rc, _, err := src.Open(ctx, id)
	return rc, err
}

func (s *Server) openIcon(ctx context.Context, name, id string) (io.ReadCloser, error) {
	src, err := s.source(name)
	if err != nil {
		return nil, err
	}
	return src.OpenIcon(ctx, id)
}

func NewHumaAPI(mux *http.ServeMux, title, version string) huma.API {
	cfg := huma.DefaultConfig(title, version)
	cfg.OpenAPIPath = "/api/openapi"
	cfg.DocsPath = "/api/docs"
	cfg.SchemasPath = "/api/schemas"
	cfg.CreateHooks = nil
	return humago.New(mux, cfg)
}

// Handler serves the browser-facing UI, REST API and session proxy.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	api := NewHumaAPI(mux, "Holtdroid", "v1")
	telemetry.Instrument(api, "ui")
	s.register(api)
	mux.Handle("/s/{provider}/{id}/", http.HandlerFunc(s.proxy))
	mux.Handle("/api/v1/watch/{token}/agent/", http.HandlerFunc(s.serveWatchAgent))
	mux.HandleFunc("GET /api/v1/watch/{token}/icon", s.serveWatchIcon)
	mux.Handle("/api/v1/auth/oidc/", s.auth.OIDCHandler())
	mux.HandleFunc("GET "+mapTilesPath+"{path...}", s.serveMapTile)
	mux.HandleFunc("GET /tunnel.sh", s.serveTunnelScript)
	mux.HandleFunc("GET /connect/{file}", s.serveConnectClient)
	mux.HandleFunc("GET /api/v1/recordings/{id}/files/{file}", s.serveRecordingFile)
	mux.HandleFunc("GET /api/v1/recordings/{id}/logcat.txt", s.serveRecordingLogcat)
	mux.HandleFunc("GET /api/v1/recordings/{id}/logcat.log", s.serveRecordingLogcat)
	mux.HandleFunc("GET /api/v1/recordings/{id}/export", s.serveRecordingExport)
	mux.HandleFunc("GET "+referencesPath+"/{id}/image", s.serveReferenceImage)
	mux.HandleFunc("GET "+referencesPath+"/{id}/thumbnail", s.serveReferenceThumbnail)
	mux.HandleFunc("GET /api/v1/shared/{token}/files/{file}", s.serveRecordingFile)
	mux.HandleFunc("GET /api/v1/shared/{token}/logcat.txt", s.serveRecordingLogcat)
	mux.HandleFunc("GET /api/v1/shared/{token}/logcat.log", s.serveRecordingLogcat)
	mux.HandleFunc("GET /api/v1/shared/{token}/export", s.serveRecordingExport)
	mux.Handle("/", s.uiHandler())
	if s.cfg.WebDriver.Enabled {
		s.registerWebDriver(mux)
	}
	if s.cfg.MCP.Enabled {
		mux.Handle("/api/v1/mcp", s.mcpHTTPHandler())
		mux.HandleFunc("GET /api/v1/mcp/skill", serveMCPSkillBundle)
	}

	protected := s.auth.Middleware(tokenScopes(mux))
	optional := s.auth.Optional(mux)
	return audit.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case p == "/healthz":
			w.WriteHeader(http.StatusOK)
		case strings.HasPrefix(p, "/api/v1/auth"), strings.HasPrefix(p, "/api/openapi"), strings.HasPrefix(p, "/api/v1/shared/"), strings.HasPrefix(p, "/api/v1/watch/"),
			p == "/api/v1/connect/enroll", p == "/api/v1/connect/refresh",
			strings.HasPrefix(p, "/api/docs"), strings.HasPrefix(p, "/api/schemas"):
			optional.ServeHTTP(w, r)
		case p == uploadPath && r.Method == http.MethodPost:
			r.Body = http.MaxBytesReader(w, r.Body, int64(s.cfg.Uploads.MaxSize)+1<<20)
			protected.ServeHTTP(w, r)
		case strings.HasPrefix(p, "/api/"), strings.HasPrefix(p, "/s/"):
			protected.ServeHTTP(w, r)
		case strings.HasPrefix(p, "/wd/cdp/") && s.cfg.WebDriver.Enabled:
			s.serveWebDriverCDP(w, r)
		case strings.HasPrefix(p, "/wd/"):
			if !s.cfg.WebDriver.Enabled {
				writeWDError(w, wdErr(http.StatusNotFound, "unknown command", "the WebDriver gateway is off (webdriver.enabled)"))
				return
			}
			if p == appAutomatePrefix+"/upload" {
				r.Body = http.MaxBytesReader(w, r.Body, int64(s.cfg.Uploads.MaxSize)+1<<20)
			}
			protected.ServeHTTP(w, r)
		default:
			mux.ServeHTTP(w, r)
		}
	}))
}

// InternalHandler serves endpoints only agents and the ssh-gateway call; it must never be
// exposed through the ingress.
func (s *Server) InternalHandler() http.Handler {
	mux := http.NewServeMux()
	s.registerAgentInternal(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	sshgw.RegisterSSHSessions(contract.NewAPI(mux, "Holtdroid api internal"), s)
	mux.HandleFunc(tunnelProxyPath+"{provider}/{id}/", s.serveTunnelProxy)
	return mux
}

func (s *Server) registerAgentInternal(mux *http.ServeMux) {
	mux.HandleFunc("GET /internal/artifacts/{key}", func(w http.ResponseWriter, r *http.Request) {
		rc, size, err := s.cache.OpenAPK(r.Context(), r.PathValue("key"))
		if errors.Is(err, storage.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer rc.Close()
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		_, _ = io.Copy(w, rc)
	})
	mux.HandleFunc("GET /internal/app-data/{key...}", s.serveInternalAppData)
	mux.HandleFunc("GET /internal/webview/{id}", s.serveInternalWebView)
	mux.HandleFunc("GET "+internalScriptURL+"{id}", s.serveInternalScripts)
	if s.cfg.WebDriver.Enabled {
		mux.HandleFunc("GET "+chromedriverPath+"{major}", s.serveChromedriver)
	}
	mux.HandleFunc("GET /internal/media/{user}/{id}", s.serveInternalMedia)
	mux.HandleFunc("PUT /internal/recordings/{user}/{id}/{secret}/{file}", s.serveRecordingUpload)
}

func (s *Server) artifactURL(key string) string {
	return strings.TrimRight(s.cfg.InternalURL, "/") + "/internal/artifacts/" + key
}

// AgentInternalHandler is the part of InternalHandler session agents use,
// the only part a provider's relay reaches.
func (s *Server) AgentInternalHandler() http.Handler {
	mux := http.NewServeMux()
	s.registerAgentInternal(mux)
	return mux
}

// OpenAPI returns the UI API description, used to generate the web client.
func OpenAPI() *huma.OpenAPI {
	a, _ := auth.New(context.Background(), auth.Config{Mode: auth.ModeNone}, nil, "")
	s := &Server{auth: a, sources: map[string]*source.Source{}, providers: map[string]contract.Provider{}}
	api := NewHumaAPI(http.NewServeMux(), "Holtdroid", "v1")
	s.register(api)
	return api.OpenAPI()
}

func (s *Server) uiHandler() http.Handler {
	if s.ui == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "web UI not built into this binary", http.StatusNotFound)
		})
	}
	files := http.FileServerFS(s.ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name != "" {
			if f, err := s.ui.Open(name); err == nil {
				_ = f.Close()
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, s.ui, "index.html")
	})
}
