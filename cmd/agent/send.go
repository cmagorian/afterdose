package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/oauth2"

	"afterdose/internal/model"
	"afterdose/internal/source/carelink"
	"afterdose/internal/wall"
)

const (
	day = 24 * time.Hour

	// piece is the longest span one report covers.
	piece = 28 * day
)

// agentName is the User-Agent on every CareLink request.
type agentName string

func (name agentName) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", string(name))
	return http.DefaultTransport.RoundTrip(r)
}

// send pulls the last days of doses from CareLink and sends each report to the
// overlay, then the notes on the last day's doses.
func send(ctx context.Context, cfg settings, days int) error {
	s, err := load(cfg.Dir)
	if err != nil {
		return err
	}
	if s.Server == "" || s.CareLink.RefreshToken == "" {
		return errors.New("run glucose-agent connect and glucose-agent signin first")
	}

	// oauth2 and its clients use the HTTP client the context carries.

	web := &http.Client{Transport: agentName("glucose-agent/1")}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, web)

	app, err := carelink.Discover(ctx, web, cfg.DirectoryURL, s.CareLink.Country)
	if err != nil {
		return err
	}
	app.ClientID, app.APIURL = s.CareLink.ClientID, cfg.ReportsURL
	oauth := app.OAuth("")
	oauth.Endpoint.AuthStyle = oauth2.AuthStyleInParams

	token, err := refresh(ctx, oauth, cfg.Dir, &s)
	if err != nil {
		return err
	}
	source, client := carelink.New(oauth, app), oauth2.NewClient(ctx, oauth2.StaticTokenSource(token))

	to := wall.Of(time.Now()).Truncate(day).Add(day)
	span, sent := model.Span{From: to.AddDate(0, 0, -days), To: to}, 0
	for _, part := range span.Split(piece) {
		name := part.From.Format(time.DateOnly) + " to " + part.To.AddDate(0, 0, -1).Format(time.DateOnly)
		batch, err := source.Pull(ctx, client, model.Owner{}, part)
		if errors.Is(err, carelink.ErrNoDoseSection) {
			log.Printf("%s: CareLink has no pen data, so nothing was sent", name)
			continue
		}
		if err != nil {
			return err
		}
		for _, file := range batch.Files {
			if err := upload(ctx, s, part, file.Body); err != nil {
				return err
			}
		}
		log.Printf("%s: sent %d doses", name, len(batch.Doses))
		sent++
	}
	if sent == 0 {
		return errors.New("CareLink has no pen data for these days. Check that MiniMed Go still syncs")
	}
	return sendNotes(ctx, s, source, client)
}

// sendNotes sends the notes CareLink still holds, which cover about a day.
func sendNotes(ctx context.Context, s state, source *carelink.Source, client *http.Client) error {
	notes, err := source.Notes(ctx, client)
	if err != nil {
		return fmt.Errorf("the doses were sent, but not the notes: %w", err)
	}
	body, err := json.Marshal(notes)
	if err != nil {
		return err
	}
	if err := post(ctx, s, "/agent/notes", "application/json", body); err != nil {
		return err
	}
	written := 0
	for _, n := range notes {
		if n.Note != "" {
			written++
		}
	}
	log.Printf("recent doses: %d, with a note: %d", len(notes), written)
	return nil
}

// refresh gets a new access token and saves the new refresh token before
// anything else runs, because the old one may stop working.
func refresh(ctx context.Context, oauth *oauth2.Config, dir string, s *state) (*oauth2.Token, error) {
	token, err := oauth.TokenSource(ctx, &oauth2.Token{RefreshToken: s.CareLink.RefreshToken}).Token()

	// The raw error can carry CareLink's response, so only the status is shown.

	var refused *oauth2.RetrieveError
	if errors.As(err, &refused) {
		return nil, fmt.Errorf("CareLink refused the saved sign-in (status %d). If it happens again, sign in again and run glucose-agent signin", refused.Response.StatusCode)
	}
	if err != nil {
		return nil, fmt.Errorf("could not reach CareLink to refresh the sign-in: %w", err)
	}
	s.CareLink.RefreshToken = token.RefreshToken
	return token, save(dir, *s)
}

// upload sends one report. It replaces the doses the overlay holds for span.
func upload(ctx context.Context, s state, span model.Span, report []byte) error {
	days := url.Values{"from": {span.From.Format(time.DateOnly)}, "to": {span.To.Format(time.DateOnly)}}
	return post(ctx, s, "/agent/uploads?"+days.Encode(), "text/csv", report)
}

// post sends one body to the overlay with the agent's key.
func post(ctx context.Context, s state, path, contentType string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Server+"/api/v1"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.Key)
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach the overlay: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		var answer struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&answer)
		return fmt.Errorf("the overlay refused the data: status %d %s", resp.StatusCode, answer.Error)
	}
	return nil
}
