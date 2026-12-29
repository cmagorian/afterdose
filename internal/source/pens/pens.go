// Package pens reads insulin doses from files that cover pens with no open interface.
//
// Many pens hand their doses to a shared service, so one reader per service
// covers several pens. The pen log is a plain table for every other pen.
package pens

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/oauth2"

	"afterdose/internal/insulin"
	"afterdose/internal/model"
	"afterdose/internal/source"
)

// errNoLocalTime refuses a dose stamped in UTC alone, because it would land at
// the wrong hour of the patient's day.
var errNoLocalTime = errors.New("its time has no local offset")

// entry is one dose as a file states it. Insulin and action are "" when the file leaves them out.
type entry struct {
	time    time.Time
	units   float64
	insulin string
	action  string
	carbs   float64
	note    string
}

// Source reads one kind of file. It has no sign-in.
type Source struct {
	name  string
	label string
	files model.Files
	read  func(body []byte) ([]entry, error)

	// manual means a person typed the doses.
	manual bool
}

// each decodes a JSON list one item at a time, so a large file never sits in
// memory decoded. It stops at the first error.
func each[T any](body []byte, use func(item T) error) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	if start, err := decoder.Token(); err != nil || start != json.Delim('[') {
		return errors.New("the file is not the expected JSON list")
	}
	for n := 1; decoder.More(); n++ {
		var item T
		if err := decoder.Decode(&item); err != nil {
			return fmt.Errorf("record %d is unreadable", n)
		}
		if err := use(item); err != nil {
			return fmt.Errorf("record %d: %w", n, err)
		}
	}
	if _, err := decoder.Token(); err != nil {
		return errors.New("the file is cut short")
	}
	return nil
}

// All lists every kind of file, one source each.
func All() []source.Source {
	return []source.Source{
		&Source{name: "nightscout", label: "NovoPen and others (Nightscout)", read: readNightscout,
			files: model.Files{Accept: ".json", Hint: "The treatments.json file from your Nightscout site"}},
		&Source{name: "tidepool", label: "Tidepool", read: readTidepool,
			files: model.Files{Accept: ".json", Hint: "A JSON export from Tidepool"}},
		&Source{name: "penlog", label: "Any other pen (CSV)", read: readLog, manual: true,
			files: model.Files{Accept: ".csv", Hint: "A CSV with Time and Units columns, and optional Insulin, Carbs, and Note columns"}},
	}
}

// Name is the key stored on links.
func (s *Source) Name() string { return s.name }

// Label is the name a person reads.
func (s *Source) Label() string { return s.label }

// OAuth is empty, so the source takes files alone.
func (s *Source) OAuth() *oauth2.Config { return &oauth2.Config{} }

// Sandbox reports whether the data is made up for testing.
func (s *Source) Sandbox() bool { return false }

// Pull fails, because there is no account to pull from.
func (s *Source) Pull(context.Context, *http.Client, model.Owner, model.Span) (model.Batch, error) {
	return model.Batch{}, fmt.Errorf("%s: takes files only", s.name)
}

// Files describes the file the source reads.
func (s *Source) Files() model.Files { return s.files }

// Upload keeps the doses in a file and drops the rest of it, because an export
// can hold much more health data than the chart needs.
func (s *Source) Upload(body []byte, owner model.Owner) (model.Batch, error) {
	entries, err := s.read(body)
	if err != nil {
		return model.Batch{}, fmt.Errorf("%s: %w", s.name, err)
	}
	batch := model.Batch{Notes: []model.DoseNote{}}
	var times []time.Time
	for i, e := range entries {
		if e.units <= 0 {
			return model.Batch{}, fmt.Errorf("%s: dose %d has no units", s.name, i+1)
		}
		known, _ := insulin.Find(insulin.Match(e.insulin))
		dose := model.Dose{Owner: owner, Time: e.time, Units: e.units, Kind: cmp.Or(known.Action, e.action),
			Manual: s.manual, CarbsG: e.carbs, Stated: e.insulin}
		batch.Doses = append(batch.Doses, dose)
		if e.note != "" {
			batch.Notes = append(batch.Notes, model.DoseNote{DoseKey: model.DoseKey{Owner: owner, Time: e.time, Units: e.units}, Note: e.note})
		}
		times = append(times, e.time)
	}
	batch.Span = model.DaySpan(times...)
	return batch, nil
}
