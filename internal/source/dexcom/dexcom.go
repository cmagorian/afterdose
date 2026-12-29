// Package dexcom pulls glucose readings from Dexcom API V3.
package dexcom

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/oauth2"

	"afterdose/internal/config"
	"afterdose/internal/model"
	"afterdose/internal/wall"
)

// queryLayout is the date format the egvs endpoint takes.
const queryLayout = "2006-01-02T15:04:05"

// displayLayouts cover displayTime with and without a UTC offset.
var displayLayouts = []string{time.RFC3339, queryLayout}

// Source reads one patient's estimated glucose values.
type Source struct {
	oauth *oauth2.Config
	app   config.App
}

// New builds the Dexcom source.
func New(oauth *oauth2.Config, app config.App) *Source {
	return &Source{oauth: oauth, app: app}
}

// Name is the key stored on links.
func (s *Source) Name() string { return "dexcom" }

// Label is the name a person reads.
func (s *Source) Label() string { return "Dexcom G7" }

// OAuth describes how a patient authorizes Dexcom.
func (s *Source) OAuth() *oauth2.Config { return s.oauth }

// Sandbox reports whether the data is made up for testing.
func (s *Source) Sandbox() bool { return s.app.Sandbox() }

// egvs is the body of GET /v3/users/self/egvs.
type egvs struct {
	Records []record `json:"records"`
}

// record is one reading. Value is nil when the sensor reports no number.
type record struct {
	RecordID    string `json:"recordId"`
	DisplayTime string `json:"displayTime"`
	Value       *int   `json:"value"`
	Trend       string `json:"trend"`
}

// Pull fetches readings for span. Dexcom filters on UTC system time, so the
// query is padded by a day and the store clips the batch back to span.
func (s *Source) Pull(ctx context.Context, client *http.Client, owner model.Owner, span model.Span) (model.Batch, error) {
	query := span.Pad(24 * time.Hour)
	body, err := s.fetch(ctx, client, query)
	if err != nil {
		return model.Batch{}, err
	}
	glucose, err := parse(body, owner)
	if err != nil {
		return model.Batch{}, err
	}
	file := model.RawFile{Owner: owner, From: query.From, To: query.To, Body: body}
	return model.Batch{Span: span, Glucose: glucose, Files: []model.RawFile{file}}, nil
}

// fetch returns the raw egvs body for query.
func (s *Source) fetch(ctx context.Context, client *http.Client, query model.Span) ([]byte, error) {
	params := url.Values{
		"startDate": {query.From.Format(queryLayout)},
		"endDate":   {query.To.Format(queryLayout)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.app.APIURL+"/v3/users/self/egvs?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	// The body is left out of the error because it can hold patient data.

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dexcom: egvs returned status %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

// parse maps an egvs body to glucose rows.
func parse(body []byte, owner model.Owner) ([]model.Glucose, error) {
	var resp egvs
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("dexcom: decode egvs: %w", err)
	}
	glucose := make([]model.Glucose, 0, len(resp.Records))
	for _, r := range resp.Records {

		// A reading with no value has nothing to plot.

		if r.Value == nil {
			continue
		}
		t, err := wall.Parse(r.DisplayTime, displayLayouts...)
		if err != nil {
			return nil, fmt.Errorf("dexcom: record %s: %w", r.RecordID, err)
		}
		glucose = append(glucose, model.Glucose{Owner: owner, RecordID: r.RecordID, Time: t, MgDL: *r.Value, Trend: r.Trend})
	}
	return glucose, nil
}
