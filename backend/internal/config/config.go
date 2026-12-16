// Package config reads DLTree's environment configuration.
// docs/design/overview.md#configuration lists every variable.
package config

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
)

// Config is the process configuration.
type Config struct {
	HTTPAddr            string
	ConfigDir           string
	CacheDir            string
	DownloadsDir        string
	DBPath              string
	StaticDir           string
	AdminPassword       string
	IndexToken          string
	UploadMaxBytes      int64
	MegaCmdDir          string
	SessionCookieSecure bool
	DBReadConnections   int
}

// UploadsDir is where uploads wait while they import.
func (c Config) UploadsDir() string { return filepath.Join(c.CacheDir, "uploads") }

// VoiceActorCreditsPath is the optional list of voice actor credits that hold
// a slash but name one performer.
func (c Config) VoiceActorCreditsPath() string {
	return filepath.Join(c.ConfigDir, "voice-actor-credits.txt")
}

// AuthRequired reports whether the admin UI needs a sign-in.
func (c Config) AuthRequired() bool { return c.AdminPassword != "" }

// Load reads the configuration through lookup (os.LookupEnv in production).
func Load(lookup func(string) (string, bool)) (Config, error) {
	getenv := func(key string) string {
		v, _ := lookup(key)
		return v
	}
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	staticDir := "/app/static"
	if v, ok := lookup("DLTREE_STATIC_DIR"); ok {
		staticDir = strings.TrimSpace(v)
	}
	c := Config{
		HTTPAddr:      get("DLTREE_HTTP_ADDR", "0.0.0.0:7648"),
		ConfigDir:     get("DLTREE_CONFIG_DIR", "/config"),
		CacheDir:      get("DLTREE_CACHE_DIR", "/cache"),
		DownloadsDir:  get("DLTREE_DOWNLOADS_DIR", "/downloads"),
		StaticDir:     staticDir,
		AdminPassword: getenv("DLTREE_ADMIN_PASSWORD"),
		IndexToken:    strings.TrimSpace(getenv("DLTREE_INDEX_TOKEN")),
		MegaCmdDir:    get("DLTREE_MEGACMD_DIR", ""),
	}
	c.DBPath = get("DLTREE_DB_PATH", filepath.Join(c.ConfigDir, "dltree.db"))

	uploadMB, err := positiveInt(get("DLTREE_UPLOAD_MAX_MB", "512"), "DLTREE_UPLOAD_MAX_MB")
	if err != nil {
		return Config{}, err
	}
	if int64(uploadMB) > math.MaxInt64>>20 {
		return Config{}, fmt.Errorf("config: DLTREE_UPLOAD_MAX_MB is too large")
	}
	c.UploadMaxBytes = int64(uploadMB) << 20

	if c.DBReadConnections, err = positiveInt(get("DLTREE_DB_READ_CONNECTIONS", "4"), "DLTREE_DB_READ_CONNECTIONS"); err != nil {
		return Config{}, err
	}
	if c.SessionCookieSecure, err = strconv.ParseBool(get("DLTREE_SESSION_COOKIE_SECURE", "false")); err != nil {
		return Config{}, fmt.Errorf("config: DLTREE_SESSION_COOKIE_SECURE must be true or false")
	}
	return c, nil
}

func positiveInt(s, name string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("config: %s must be a positive integer", name)
	}
	return n, nil
}
