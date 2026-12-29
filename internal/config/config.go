// Package config reads settings from the environment.
package config

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
	"golang.org/x/oauth2"
)

// Config is every setting the app reads.
type Config struct {
	Addr        string `env:"ADDR" envDefault:"127.0.0.1:8080"`
	BaseURL     string `env:"BASE_URL" envDefault:"http://localhost:8080"`
	DatabaseURL string `env:"DATABASE_URL" envDefault:"sqlite:overlay.db"`

	// SecretKey is 32 random bytes, base64 encoded. It encrypts tokens and raw files.
	SecretKey string `env:"SECRET_KEY,required"`

	// SyncSecret guards the endpoint an external scheduler calls each night.
	SyncSecret string `env:"SYNC_SECRET,required"`

	// Each sync re-reads Overlap before the newest data, and never reaches back past Backfill.
	Overlap  time.Duration `env:"SYNC_OVERLAP" envDefault:"336h"`
	Backfill time.Duration `env:"SYNC_BACKFILL" envDefault:"2160h"`

	Dexcom   App `envPrefix:"DEXCOM_"`
	CareLink App `envPrefix:"CARELINK_"`
}

// App is one OAuth 2.0 client registration and the API it unlocks.
type App struct {
	ClientID     string   `env:"CLIENT_ID"`
	ClientSecret string   `env:"CLIENT_SECRET"`
	AuthURL      string   `env:"AUTH_URL"`
	TokenURL     string   `env:"TOKEN_URL"`
	APIURL       string   `env:"API_URL"`
	ProfileURL   string   `env:"PROFILE_URL"`
	RecentURL    string   `env:"RECENT_URL"`
	Scopes       []string `env:"SCOPES" envSeparator:" "`
}

// Load reads the environment.
func Load() (Config, error) {
	return env.ParseAs[Config]()
}

// Key decodes SecretKey.
func (c Config) Key() ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(c.SecretKey)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("config: SECRET_KEY must be 32 bytes, base64 encoded")
	}
	return key, nil
}

// Secure reports whether people reach the app over https.
func (c Config) Secure() bool {
	return strings.HasPrefix(c.BaseURL, "https:")
}

// CallbackURL is where a source sends the patient back after sign-in.
func (c Config) CallbackURL(source string) string {
	return c.BaseURL + "/api/v1/links/" + source + "/callback"
}

// Sandbox reports whether the API serves data its provider made up for testing.
func (a App) Sandbox() bool {
	return strings.Contains(a.APIURL, "sandbox")
}

// OAuth builds the client configuration for one source.
func (a App) OAuth(redirectURL string) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     a.ClientID,
		ClientSecret: a.ClientSecret,
		Endpoint:     oauth2.Endpoint{AuthURL: a.AuthURL, TokenURL: a.TokenURL},
		RedirectURL:  redirectURL,
		Scopes:       a.Scopes,
	}
}

// Private reports whether an address keeps what is sent to it unreadable on the
// way: https, or a server on this computer.
func Private(u *url.URL) bool {
	ip := net.ParseIP(u.Hostname())
	local := u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
	return u.Scheme == "https" || (u.Scheme == "http" && local)
}
