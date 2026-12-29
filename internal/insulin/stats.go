package insulin

import (
	"cmp"
	"slices"
	"time"

	"afterdose/internal/model"
)

// Glucose is in range from low to high, in mg/dL.
const (
	low  = 70
	high = 180
)

const (
	// hours is how long after a dose its effect is followed.
	hours = 4

	// active is how long an earlier dose can still be lowering glucose.
	active = 4 * time.Hour

	// near is how close a reading must be to stand for a moment.
	near = 10 * time.Minute
)

// slow insulins work over many hours, so a change in the first few says little.
var slow = map[string]bool{model.IntermediateActing: true, model.LongActing: true}

// Summarize sums up a span's readings and doses. Both are sorted by time. Primes are left out.
func Summarize(glucose []model.Glucose, doses []model.Dose) model.Stats {
	doses = slices.DeleteFunc(slices.Clone(doses), func(d model.Dose) bool { return d.Prime })
	days := map[time.Time]bool{}
	groups := map[model.Insulin][]model.Dose{}
	for _, d := range doses {
		days[d.Time.Truncate(24*time.Hour)] = true
		groups[identity(d)] = append(groups[identity(d)], d)
	}
	stats := model.Stats{Glucose: summarizeGlucose(glucose), DoseDays: len(days), Insulins: []model.InsulinStats{}}
	for who, group := range groups {
		units := 0.0
		for _, d := range group {
			units += d.Units
		}
		stats.Insulins = append(stats.Insulins, model.InsulinStats{
			Insulin:     who,
			Doses:       len(group),
			MeanUnits:   units / float64(len(group)),
			UnitsPerDay: units / float64(len(days)),
			Response:    response(who, group, doses, glucose),
		})
	}
	slices.SortFunc(stats.Insulins, func(a, b model.InsulinStats) int {
		return cmp.Or(cmp.Compare(b.Doses, a.Doses), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Action, b.Action))
	})
	return stats
}

// identity is the insulin a dose counts under. A dose with no known insulin keeps only its action.
func identity(d model.Dose) model.Insulin {
	known, ok := Find(d.Insulin)
	if !ok {
		return model.Insulin{Action: d.Kind}
	}
	return known
}

func summarizeGlucose(glucose []model.Glucose) model.GlucoseStats {
	stats := model.GlucoseStats{Readings: len(glucose)}
	if len(glucose) == 0 {
		return stats
	}
	share := 100 / float64(len(glucose))
	for _, g := range glucose {
		stats.MeanMgDL += float64(g.MgDL) / float64(len(glucose))
		switch {
		case g.MgDL < low:
			stats.LowPercent += share
		case g.MgDL > high:
			stats.HighPercent += share
		default:
			stats.InRangePercent += share
		}
	}
	return stats
}

// response averages the glucose change at each hour after a group's doses. A
// slow insulin has none.
func response(who model.Insulin, group, all []model.Dose, glucose []model.Glucose) []model.Response {
	rows := []model.Response{}
	if slow[who.Action] {
		return rows
	}
	for h := 1; h <= hours; h++ {
		row := model.Response{Hours: h}
		for _, d := range group {
			end := d.Time.Add(time.Duration(h) * time.Hour)
			before, ok := readingAt(glucose, d.Time)
			after, okAfter := readingAt(glucose, end)
			if !ok || !okAfter {
				continue
			}
			into := &row.Alone
			if d.CarbsG > 0 || overlaps(d, all, end) {
				into = &row.Mixed
			}
			into.Doses++
			into.MgDL += (float64(after-before) - into.MgDL) / float64(into.Doses)
		}
		rows = append(rows, row)
	}
	return rows
}

// overlaps reports whether another dose, long-acting ones aside, could change
// glucose between d and end.
func overlaps(d model.Dose, all []model.Dose, end time.Time) bool {
	return slices.ContainsFunc(all, func(o model.Dose) bool {
		return o.ID != d.ID && identity(o).Action != model.LongActing && o.Time.After(d.Time.Add(-active)) && o.Time.Before(end)
	})
}

// readingAt returns the reading nearest to t, if one is near.
func readingAt(glucose []model.Glucose, t time.Time) (int, bool) {
	i, _ := slices.BinarySearchFunc(glucose, t, func(g model.Glucose, t time.Time) int { return g.Time.Compare(t) })
	best, away := 0, near+1
	for _, g := range glucose[max(0, i-1):min(len(glucose), i+1)] {
		if d := g.Time.Sub(t).Abs(); d < away {
			best, away = g.MgDL, d
		}
	}
	return best, away <= near
}
