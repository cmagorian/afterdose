package carelink

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"afterdose/internal/model"
	"afterdose/internal/source/table"
	"afterdose/internal/wall"
)

// section is the second cell of the marker line that opens the dose section.
const section = "InPen/MDI"

// ErrNoDoseSection means the file has no InPen/MDI section. CareLink leaves it
// out for days before the pen was in use.
var ErrNoDoseSection = errors.New("carelink: csv has no " + section + " section")

// markerPrefix starts the first cell of every section marker line.
const markerPrefix = "-------"

// timeLayouts read the Date and Time cells joined by a space.
var timeLayouts = []string{"2006/01/02 15:04:05"}

// Date and Time build each dose's wall-clock time.
const (
	dateColumn = "Date"
	timeColumn = "Time"
)

// amount is one column a dose amount can come from. A label can precede the number.
type amount struct {
	column string
	label  string
	manual bool
}

// amounts lists the dose amount columns in priority order.
// The first non-empty cell gives Units; a row with none is a status row.
var amounts = []amount{
	{"Dose Delivered Amount (U)", "", false},
	{"User Logged Delivered Amount", "Insulin:", true},
}

// setters copy one cell each into a dose.
var setters = []struct {
	column string
	set    func(*model.Dose, string) error
}{
	{"InPen Dose Type", func(d *model.Dose, v string) error { d.Prime = v == "PRIME"; return nil }},
	{"Insulin Type", func(d *model.Dose, v string) error { d.Kind = v; return nil }},
	{"Dose Calculator Carb Input (grams)", number(func(d *model.Dose) *float64 { return &d.CarbsG })},
	{"Dose Calculator Recommended Amount", number(func(d *model.Dose) *float64 { return &d.RecommendedUnits })},
}

// Parse reads the InPen/MDI section of a CareLink CSV export into doses.
func Parse(body []byte, owner model.Owner) ([]model.Dose, error) {
	doses := []model.Dose{}
	inside := false
	var columns table.Header
	for cells, err := range table.Rows(body) {
		switch {
		case err != nil:
			return nil, fmt.Errorf("carelink: %w", err)
		case isMarker(cells) && columns != nil:
			return doses, nil
		case isMarker(cells):
			inside = len(cells) > 1 && cells[1] == section
			continue
		case !inside:
			continue
		case columns == nil:
			if columns, err = table.Index(cells, required()...); err != nil {
				return nil, fmt.Errorf("carelink: %s: %w", section, err)
			}
			continue
		}
		dose, ok, err := toDose(func(name string) string { return columns.Cell(cells, name) }, owner)
		if err != nil {
			return nil, fmt.Errorf("carelink: %s dose %d: %w", section, len(doses)+1, err)
		}
		if ok {
			doses = append(doses, dose)
		}
		if len(doses) > model.MaxDoses {
			return nil, model.ErrTooManyDoses
		}
	}
	if columns == nil {
		return nil, ErrNoDoseSection
	}
	return doses, nil
}

// isMarker reports whether a record opens a section.
func isMarker(r []string) bool {
	return len(r) > 0 && strings.HasPrefix(r[0], markerPrefix)
}

// required lists every column the parser reads.
func required() []string {
	names := []string{dateColumn, timeColumn}
	for _, a := range amounts {
		names = append(names, a.column)
	}
	for _, s := range setters {
		names = append(names, s.column)
	}
	return names
}

// toDose builds a dose from one row, read by column name. ok is false for status rows.
func toDose(cell func(name string) string, owner model.Owner) (model.Dose, bool, error) {
	at := slices.IndexFunc(amounts, func(a amount) bool { return cell(a.column) != "" })
	if at < 0 {
		return model.Dose{}, false, nil
	}
	dose := model.Dose{Owner: owner, Manual: amounts[at].manual}
	units := strings.TrimSpace(strings.TrimPrefix(cell(amounts[at].column), amounts[at].label))
	if units == "" {
		return model.Dose{}, false, fmt.Errorf("%s: no number", amounts[at].column)
	}
	if err := number(func(d *model.Dose) *float64 { return &d.Units })(&dose, units); err != nil {
		return model.Dose{}, false, fmt.Errorf("%s: %w", amounts[at].column, err)
	}
	t, err := wall.Parse(cell(dateColumn)+" "+cell(timeColumn), timeLayouts...)
	if err != nil {
		return model.Dose{}, false, err
	}
	dose.Time = t
	for _, s := range setters {
		if err := s.set(&dose, cell(s.column)); err != nil {
			return model.Dose{}, false, fmt.Errorf("%s: %w", s.column, err)
		}
	}
	return dose, true, nil
}

// number returns a setter that parses a cell into the field that field selects.
func number(field func(*model.Dose) *float64) func(*model.Dose, string) error {
	return func(d *model.Dose, v string) error {
		f, err := table.Number(v)
		*field(d) = f
		return err
	}
}
