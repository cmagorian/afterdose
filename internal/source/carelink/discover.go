package carelink

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"afterdose/internal/config"
)

// directory lists CareLink's regions. Each region is one flat object whose
// UseSSOConfiguration key names the key that holds its sign-in settings address.
type directory struct {
	Countries []map[string]struct {
		Region string `json:"region"`
	} `json:"supportedCountries"`
	Regions []map[string]any `json:"CP"`
}

// signIn is one region's sign-in settings.
type signIn struct {
	Server struct {
		Hostname string `json:"hostname"`
		Port     int    `json:"port"`
		Prefix   string `json:"prefix"`
	} `json:"server"`
	Endpoints struct {
		Token string `json:"token_endpoint_path"`
	} `json:"system_endpoints"`
}

// Discover finds the token, profile, and recent-data addresses for a country. The steps
// follow github.com/ondrej1024/carelink-python-client.
func Discover(ctx context.Context, client *http.Client, directoryURL, country string) (config.App, error) {
	found, err := fetchJSON[directory](ctx, client, "discover", http.MethodGet, directoryURL, nil)
	if err != nil {
		return config.App{}, err
	}
	region, err := found.region(strings.ToUpper(country))
	if err != nil {
		return config.App{}, err
	}
	address, err := url.Parse(text(region, text(region, "UseSSOConfiguration")))
	if err != nil || address.Host == "" {
		return config.App{}, fmt.Errorf("carelink: discover: the region has no sign-in settings")
	}
	settings, err := fetchJSON[signIn](ctx, client, "sign-in settings", http.MethodGet, address.String(), nil)
	if err != nil {
		return config.App{}, err
	}
	if settings.Server.Hostname == "" || settings.Endpoints.Token == "" {
		return config.App{}, fmt.Errorf("carelink: sign-in settings: no token address")
	}
	if !config.Private(address) {
		return config.App{}, fmt.Errorf("carelink: sign-in settings: the address does not use https")
	}
	server := url.URL{
		Scheme: address.Scheme,
		Host:   fmt.Sprintf("%s:%d", settings.Server.Hostname, settings.Server.Port),
	}
	return config.App{
		TokenURL:   server.JoinPath(settings.Server.Prefix, settings.Endpoints.Token).String(),
		ProfileURL: text(region, "baseUrlCareLink") + "/users/me",
		RecentURL:  text(region, "baseUrlCumulus") + "/display/message",
	}, nil
}

// region returns the region that serves a country.
func (d directory) region(country string) (map[string]any, error) {
	name := ""
	for _, c := range d.Countries {
		name = cmp.Or(name, c[country].Region)
	}
	for _, r := range d.Regions {
		if name != "" && text(r, "region") == name {
			return r, nil
		}
	}
	return nil, fmt.Errorf("carelink: discover: no region serves country %q", country)
}

// text returns the string under key, or "".
func text(object map[string]any, key string) string {
	s, _ := object[key].(string)
	return s
}
