package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// state is what the agent keeps between runs, readable only by its owner.
type state struct {
	Server   string `json:"server"`
	Key      string `json:"key"`
	CareLink login  `json:"careLink"`
}

// login is a CareLink sign-in. The refresh token changes on every run.
type login struct {
	ClientID     string `json:"clientId"`
	Country      string `json:"country"`
	RefreshToken string `json:"refreshToken"`
}

// defaultDir is the agent's folder in the user's application settings.
func defaultDir() (string, error) {
	base, err := os.UserConfigDir()
	return filepath.Join(base, "glucose-agent"), err
}

func statePath(dir string) string { return filepath.Join(dir, "state.json") }

// load reads the state. A missing file is an empty state.
func load(dir string) (state, error) {
	var s state
	data, err := os.ReadFile(statePath(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if json.Unmarshal(data, &s) != nil {
		return s, fmt.Errorf("%s is damaged. Delete it, then connect and sign in again", statePath(dir))
	}
	return s, nil
}

// save replaces the state file in one step, so a crash never leaves half of it.
func save(dir string, s state) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), statePath(dir))
}

// update changes part of the saved state and keeps the rest.
func update(dir string, change func(*state)) error {
	s, err := load(dir)
	if err != nil {
		return err
	}
	change(&s)
	return save(dir, s)
}

// readLogin reads the logindata.json that carelink-python-client's login script writes.
func readLogin(path string) (login, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return login{}, err
	}
	var file struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ClientID     string `json:"client_id"`
	}
	if json.Unmarshal(data, &file) != nil || file.RefreshToken == "" || file.ClientID == "" {
		return login{}, fmt.Errorf("%s is not a CareLink sign-in file", path)
	}
	country, err := countryOf(file.AccessToken)
	return login{ClientID: file.ClientID, Country: country, RefreshToken: file.RefreshToken}, err
}

// countryOf reads the account's country from an access token's payload.
func countryOf(accessToken string) (string, error) {
	var claims struct {
		Details struct {
			Country string `json:"country"`
		} `json:"token_details"`
	}
	parts := strings.Split(accessToken, ".")
	if len(parts) != 3 {
		return "", errors.New("the sign-in file has no readable access token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil || json.Unmarshal(payload, &claims) != nil || claims.Details.Country == "" {
		return "", errors.New("the sign-in file's access token names no country")
	}
	return claims.Details.Country, nil
}
