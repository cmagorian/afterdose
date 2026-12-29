package insulin

import (
	"math"
	"slices"
	"time"

	"afterdose/internal/model"
)

// Reach is how far apart a dose and its note can be stamped.
const Reach = 2 * time.Minute

// Distinct drops a dose that another source already gave. Two sources can carry
// the same pen, so the same units within Reach count as one dose. Doses are
// sorted by time, and the first one stays.
func Distinct(doses []model.Dose) []model.Dose {
	kept := []model.Dose{}
	for _, d := range doses {
		if !repeats(kept, d) {
			kept = append(kept, d)
		}
	}
	return kept
}

// repeats reports whether a kept dose from another source is the same as d.
func repeats(kept []model.Dose, d model.Dose) bool {
	for i := len(kept) - 1; i >= 0 && d.Time.Sub(kept[i].Time) <= Reach; i-- {
		if kept[i].Source != d.Source && sameUnits(kept[i].Units, d.Units) {
			return true
		}
	}
	return false
}

func sameUnits(a, b float64) bool { return math.Abs(a-b) < 0.01 }

// Label names the insulin in each dose. A person's choice comes first, then what
// the source stated, then the dose's note, then the insulin the pen holds. Only a pen dose of the same
// action takes the pen's insulin.
func Label(doses []model.Dose, notes []model.DoseNote, choices []model.InsulinChoice, pen string) {
	for i := range doses {
		d := &doses[i]
		note, _ := closest(*d, notes, func(n model.DoseNote) model.DoseKey { return n.DoseKey })
		choice, _ := closest(*d, choices, func(c model.InsulinChoice) model.DoseKey { return c.DoseKey })
		held, _ := Find(pen)
		fromPen := ""
		if !d.Manual && held.Action == d.Kind {
			fromPen = held.Name
		}

		d.Note = note.Note
		for _, option := range []struct {
			insulin string
			from    model.InsulinFrom
		}{{choice.Insulin, model.FromChoice}, {Match(d.Stated), model.FromSource}, {Match(note.Note), model.FromNote}, {fromPen, model.FromPen}} {
			if option.insulin != "" {
				d.Insulin, d.InsulinFrom = option.insulin, option.from
				break
			}
		}
	}
}

// closest returns the row stamped nearest to the dose, for the same units and
// within Reach. Rows are sorted by time.
func closest[T any](d model.Dose, rows []T, key func(T) model.DoseKey) (T, bool) {
	var best T
	nearest := Reach + 1
	start, _ := slices.BinarySearchFunc(rows, d.Time.Add(-Reach), func(row T, t time.Time) int { return key(row).Time.Compare(t) })
	for _, row := range rows[start:] {
		k := key(row)
		if k.Time.After(d.Time.Add(Reach)) {
			break
		}
		away := k.Time.Sub(d.Time).Abs()
		if k.Source == d.Source && sameUnits(k.Units, d.Units) && away < nearest {
			best, nearest = row, away
		}
	}
	return best, nearest <= Reach
}
