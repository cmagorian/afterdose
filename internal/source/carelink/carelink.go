// Package carelink pulls InPen doses from a MiniMed CareLink Personal account.
//
// CareLink builds a CSV report on request. Pull reads the patient's profile,
// asks for a report over the span, polls until it is ready, downloads the CSV,
// and parses its InPen/MDI section into doses. Upload parses the same CSV when
// the patient downloads it from CareLink by hand.
package carelink

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/oauth2"

	"afterdose/internal/config"
	"afterdose/internal/model"
)

// reportTemplate holds the static keys of the generateReport body.
//
//go:embed report_request.json
var reportTemplate []byte

const (
	// dateLayout is the layout of StartDate and EndDate in the report request.
	dateLayout = "2006-01-02"

	// The report usually builds in seconds. Polling gives up after two minutes.
	pollInterval = 2 * time.Second
	maxPolls     = 60
)

// stepHeaders are the extra headers one step needs. The report service refuses
// generateReport without them.
var stepHeaders = map[string]map[string]string{
	"generateReport": {"ContentType": "application/csv", "Encoding": "BASE64", "Compression": "NONE"},
}

// Source pulls doses from CareLink.
type Source struct {
	oauth *oauth2.Config
	app   config.App
}

// New returns a CareLink source for one OAuth client registration.
func New(oauth *oauth2.Config, app config.App) *Source {
	return &Source{oauth: oauth, app: app}
}

// Name is the key stored on links.
func (s *Source) Name() string { return "carelink" }

// Label is the name a person reads.
func (s *Source) Label() string { return "InPen (CareLink)" }

// OAuth describes how a patient authorizes CareLink.
func (s *Source) OAuth() *oauth2.Config { return s.oauth }

// Sandbox reports whether the data is made up for testing.
func (s *Source) Sandbox() bool { return s.app.Sandbox() }

// profile is the signed-in patient. The JSON field names are unverified.
type profile struct {
	Username  string `json:"username"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
}

type reportID struct {
	UUID string `json:"uuid"`
}

type reportStatus struct {
	Status string `json:"status"`
}

// Pull requests a CSV report over span and parses its doses.
func (s *Source) Pull(ctx context.Context, client *http.Client, owner model.Owner, span model.Span) (model.Batch, error) {
	who, err := fetchJSON[profile](ctx, client, "profile", http.MethodGet, s.app.ProfileURL, nil)
	if err != nil {
		return model.Batch{}, err
	}
	body, err := reportRequest(who, span, time.Now())
	if err != nil {
		return model.Batch{}, err
	}
	report, err := fetchJSON[reportID](ctx, client, "generateReport", http.MethodPost, s.app.APIURL+"/reports/generateReport", body)
	if err != nil {
		return model.Batch{}, err
	}
	if err := s.await(ctx, client, report.UUID); err != nil {
		return model.Batch{}, err
	}
	file, err := locate(ctx, client, "reportCsv", s.reportURL("reportCsv", report.UUID, url.Values{"dMInFileName": {"false"}}))
	if err != nil {
		return model.Batch{}, err
	}

	// The file sits on another company's host, so it is fetched without the patient's token.

	csv, err := fetch(ctx, http.DefaultClient, "download", http.MethodGet, file, nil)
	if err != nil {
		return model.Batch{}, err
	}
	doses, err := Parse(csv, owner)
	return batch(csv, owner, span, doses), err
}

// Files describes the CSV export Upload reads.
func (s *Source) Files() model.Files {
	return model.Files{Accept: ".csv", Hint: "A CSV export downloaded from CareLink", Agent: true}
}

// Upload parses a CSV export the patient downloaded. The span covers the days its doses fall on.
func (s *Source) Upload(body []byte, owner model.Owner) (model.Batch, error) {
	doses, err := Parse(body, owner)
	times := make([]time.Time, len(doses))
	for i, d := range doses {
		times[i] = d.Time
	}
	return batch(body, owner, model.DaySpan(times...), doses), err
}

// batch holds the doses of one CSV and the CSV itself, so a fixed parser can re-read it.
func batch(csv []byte, owner model.Owner, span model.Span, doses []model.Dose) model.Batch {
	file := model.RawFile{Owner: owner, From: span.From, To: span.To, Body: csv}
	return model.Batch{Span: span, Doses: doses, Files: []model.RawFile{file}}
}

// reportRequest fills the template's dynamic keys for one patient and span.
// EndDate is inclusive, so it is the last day the span touches.
func reportRequest(who profile, span model.Span, now time.Time) ([]byte, error) {
	body := map[string]any{}
	if err := json.Unmarshal(reportTemplate, &body); err != nil {
		return nil, fmt.Errorf("carelink: report template: %w", err)
	}
	start := span.From.Format(dateLayout)
	maps.Copy(body, map[string]any{
		"PatientUsername":        who.Username,
		"FirstName":              who.FirstName,
		"LastName":               who.LastName,
		"StartDate":              start,
		"EndDate":                span.To.Add(-time.Nanosecond).Format(dateLayout),
		"DeviceSettingsDateTime": start,
		"ClientTime":             now.Format(time.RFC3339),
	})
	return json.Marshal(body)
}

// await polls the report status until it reads READY.
func (s *Source) await(ctx context.Context, client *http.Client, uuid string) error {
	for range maxPolls {
		status, err := fetchJSON[reportStatus](ctx, client, "reportStatus", http.MethodGet, s.reportURL("reportStatus", uuid, nil), nil)
		if err != nil {
			return err
		}
		if status.Status == "READY" {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
	return fmt.Errorf("carelink: report not ready after %d polls", maxPolls)
}

// reportURL addresses one report endpoint for one report.
func (s *Source) reportURL(endpoint, uuid string, extra url.Values) string {
	query := url.Values{"uuid": {uuid}}
	maps.Copy(query, extra)
	return s.app.APIURL + "/reports/" + endpoint + "?" + query.Encode()
}

// open sends one request and returns its response when the status is want.
// It never follows a redirect, because client would send the token along.
// Errors name the step and status, never the address or the body.
func open(ctx context.Context, client *http.Client, step, method, target string, body []byte, want int) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("carelink: %s: cannot build the request", step)
	}
	if !config.Private(req.URL) {
		return nil, fmt.Errorf("carelink: %s: the address does not use https", step)
	}
	req.Header.Set("Accept", "application/json, text/csv")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, value := range stepHeaders[step] {
		req.Header.Set(name, value)
	}
	direct := *client
	direct.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := direct.Do(req)
	if err != nil {
		var failed *url.Error
		if errors.As(err, &failed) {
			err = failed.Err
		}
		return nil, fmt.Errorf("carelink: %s: %w", step, err)
	}
	if resp.StatusCode != want {
		resp.Body.Close()
		return nil, fmt.Errorf("carelink: %s: status %d", step, resp.StatusCode)
	}
	return resp, nil
}

// fetch sends one request and returns the body of a 200 response.
func fetch(ctx context.Context, client *http.Client, step, method, target string, body []byte) ([]byte, error) {
	resp, err := open(ctx, client, step, method, target, body, http.StatusOK)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("carelink: %s: %w", step, err)
	}
	return data, nil
}

// locate returns the address a 303 response points to.
func locate(ctx context.Context, client *http.Client, step, target string) (string, error) {
	resp, err := open(ctx, client, step, http.MethodGet, target, nil, http.StatusSeeOther)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	file, err := resp.Location()
	if err != nil {
		return "", fmt.Errorf("carelink: %s: %w", step, err)
	}
	return file.String(), nil
}

// fetchJSON sends one request and decodes its JSON response into T.
func fetchJSON[T any](ctx context.Context, client *http.Client, step, method, target string, body []byte) (T, error) {
	var out T
	data, err := fetch(ctx, client, step, method, target, body)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, fmt.Errorf("carelink: %s: decode response: %w", step, err)
	}
	return out, nil
}
