package pens

import (
	"cmp"
	"encoding/json"
	"strings"
	"time"

	"afterdose/internal/model"
	"afterdose/internal/wall"
)

// deviceLayout is Tidepool's deviceTime, the device's clock with no offset.
const deviceLayout = "2006-01-02T15:04:05"

// actions maps Tidepool's acting types to the app's.
var actions = map[string]string{
	"rapid":        model.RapidActing,
	"short":        model.ShortActing,
	"intermediate": model.IntermediateActing,
	"long":         model.LongActing,
}

// datum is one Tidepool record. Type insulin is a logged injection. Type bolus
// is a dose from Apple Health, where the InPen app writes, or from a pump.
type datum struct {
	Type       string   `json:"type"`
	Time       string   `json:"time"`
	DeviceTime string   `json:"deviceTime"`
	Offset     *int     `json:"timezoneOffset"`
	Normal     float64  `json:"normal"`
	Notes      []string `json:"notes"`
	Dose       struct {
		Total float64 `json:"total"`
	} `json:"dose"`
	Formulation struct {
		Name   string `json:"name"`
		Simple struct {
			ActingType string `json:"actingType"`
			Brand      string `json:"brand"`
		} `json:"simple"`
	} `json:"formulation"`
}

// UnmarshalJSON decodes doses in full and every other record by its type alone,
// because other types use the same names for other shapes.
func (d *datum) UnmarshalJSON(raw []byte) error {
	var kind struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &kind); err != nil {
		return err
	}
	if kind.Type != "insulin" && kind.Type != "bolus" {
		return nil
	}
	type plain datum
	return json.Unmarshal(raw, (*plain)(d))
}

// readTidepool reads Tidepool's JSON export.
func readTidepool(body []byte) ([]entry, error) {
	var entries []entry
	err := each(body, func(d datum) error {
		units := cmp.Or(d.Dose.Total, d.Normal)
		if units == 0 {
			return nil
		}
		at, err := d.local()
		if err != nil {
			return err
		}
		entries = append(entries, entry{
			time:    at,
			units:   units,
			insulin: cmp.Or(d.Formulation.Simple.Brand, d.Formulation.Name),
			action:  actions[d.Formulation.Simple.ActingType],
			note:    strings.Join(d.Notes, "\n"),
		})
		if len(entries) > model.MaxDoses {
			return model.ErrTooManyDoses
		}
		return nil
	})
	return entries, err
}

// local returns the device's clock at the dose.
func (d datum) local() (time.Time, error) {
	if at, err := wall.Parse(d.DeviceTime, deviceLayout); err == nil {
		return at, nil
	}
	if d.Offset == nil {
		return time.Time{}, errNoLocalTime
	}
	return wall.At(d.Time, *d.Offset)
}
