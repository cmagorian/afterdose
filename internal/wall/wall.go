// Package wall handles wall-clock times.
//
// Dexcom and MiniMed Go both stamp the phone's local clock. The app keeps that
// reading as-is, stored in UTC form with no offset, so both sources line up
// without any time-zone conversion.
package wall

import (
	"fmt"
	"time"
)

// Parse reads s with the first layout that fits and returns its wall-clock time.
func Parse(s string, layouts ...string) (time.Time, error) {
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return Of(t), nil
		}
	}
	return time.Time{}, fmt.Errorf("wall: no layout fits %q", s)
}

// Of returns the wall-clock reading of t, dropping its offset.
func Of(t time.Time) time.Time {
	y, m, d := t.Date()
	h, min, s := t.Clock()
	return time.Date(y, m, d, h, min, s, t.Nanosecond(), time.UTC)
}

// At returns the wall-clock time at an instant, for a clock running offset
// minutes from UTC. The source must record the offset; it is never guessed.
func At(instant string, offset int) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, instant)
	if err != nil {
		return time.Time{}, fmt.Errorf("wall: no layout fits %q", instant)
	}
	return Of(t.UTC().Add(time.Duration(offset) * time.Minute)), nil
}
