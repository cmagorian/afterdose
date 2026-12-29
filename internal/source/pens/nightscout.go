package pens

import (
	"cmp"
	"encoding/json"
	"errors"
	"time"

	"afterdose/internal/model"
	"afterdose/internal/wall"
)

// penLayout is how xDrip+ stamps the phone's own time.
const penLayout = "2006-01-02T15:04:05.000-0700"

// treatment is one Nightscout record. xDrip+ writes one for each dose it reads
// from a NovoPen or an InPen.
type treatment struct {
	CreatedAt string  `json:"created_at"`
	SysTime   string  `json:"sysTime"`
	UTCOffset int     `json:"utcOffset"`
	Insulin   float64 `json:"insulin"`
	Carbs     float64 `json:"carbs"`
	Notes     string  `json:"notes"`

	// Injections is a JSON list held in a string.
	Injections string `json:"insulinInjections"`
}

// injection is one insulin in a treatment.
type injection struct {
	Units   float64 `json:"units"`
	Insulin string  `json:"insulin"`
}

// maxInjections is the longest insulin list a treatment can carry, in bytes.
const maxInjections = 4 << 10

// readNightscout reads the body of /api/v1/treatments.json.
func readNightscout(body []byte) ([]entry, error) {
	var entries []entry
	err := each(body, func(t treatment) error {
		if t.Insulin == 0 {
			return nil
		}
		at, err := t.local()
		if err != nil {
			return err
		}
		injections, err := t.injections()
		if err != nil {
			return err
		}
		for _, j := range injections {
			entries = append(entries, entry{time: at, units: j.Units, insulin: j.Insulin, carbs: t.Carbs, note: t.Notes})
		}
		if len(entries) > model.MaxDoses {
			return model.ErrTooManyDoses
		}
		return nil
	})
	return entries, err
}

// local returns the phone's clock at the dose. Nightscout writes an offset of 0
// for any UTC stamp, so 0 says nothing about where the patient was.
func (t treatment) local() (time.Time, error) {
	if at, err := wall.Parse(t.SysTime, penLayout); err == nil {
		return at, nil
	}
	if t.UTCOffset == 0 {
		return time.Time{}, errNoLocalTime
	}
	return wall.At(t.CreatedAt, t.UTCOffset)
}

// injections lists the insulins in a treatment, or its total when it names none.
func (t treatment) injections() ([]injection, error) {
	var list []injection
	if len(t.Injections) > maxInjections {
		return nil, errors.New("its insulin list is too long")
	}
	if err := json.Unmarshal([]byte(cmp.Or(t.Injections, "[]")), &list); err != nil {
		return nil, errors.New("its insulin list is unreadable")
	}
	if len(list) == 0 {
		list = []injection{{Units: t.Insulin}}
	}
	return list, nil
}
