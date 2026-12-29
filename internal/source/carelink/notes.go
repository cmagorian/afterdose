package carelink

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"afterdose/internal/model"
	"afterdose/internal/wall"
)

// markerLayouts read the times on a dose marker.
var markerLayouts = []string{"2006-01-02T15:04:05"}

// recent is the phone app's view of the last day. The CSV report has no notes,
// so this is the only place they appear.
type recent struct {
	Patient struct {
		Markers []marker `json:"markers"`
	} `json:"patientData"`
}

// marker is one event on the phone app's chart. Only doses carry units.
type marker struct {
	DisplayTime string `json:"displayTime"`
	Timestamp   string `json:"timestamp"`
	Data        struct {
		Values struct {
			Units string `json:"insulinUnits"`
			Notes string `json:"notes"`
		} `json:"dataValues"`
	} `json:"data"`
}

// Notes reads the notes on the last day's doses. A dose without a note comes
// back with an empty one, so a deleted note is cleared too.
func (s *Source) Notes(ctx context.Context, client *http.Client) ([]model.DoseNote, error) {
	who, err := fetchJSON[profile](ctx, client, "profile", http.MethodGet, s.app.ProfileURL, nil)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]string{"username": who.Username, "role": "patient"})
	if err != nil {
		return nil, err
	}
	message, err := fetchJSON[recent](ctx, client, "recent doses", http.MethodPost, s.app.RecentURL, body)
	if err != nil {
		return nil, err
	}
	notes := []model.DoseNote{}
	for _, m := range message.Patient.Markers {
		if m.Data.Values.Units == "" {
			continue
		}
		note, err := m.note()
		if err != nil {
			return nil, err
		}
		notes = append(notes, note)
	}
	return notes, nil
}

// note reads one dose marker. Errors leave out its values.
func (m marker) note() (model.DoseNote, error) {
	units, err := strconv.ParseFloat(m.Data.Values.Units, 64)
	if err != nil {
		return model.DoseNote{}, fmt.Errorf("carelink: recent doses: units are not a number")
	}
	for _, clock := range []string{m.DisplayTime, m.Timestamp} {
		if t, err := wall.Parse(clock, markerLayouts...); err == nil {
			return model.DoseNote{DoseKey: model.DoseKey{Time: t, Units: units}, Note: m.Data.Values.Notes}, nil
		}
	}
	return model.DoseNote{}, fmt.Errorf("carelink: recent doses: no readable time")
}
