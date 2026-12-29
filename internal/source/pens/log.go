package pens

import (
	"errors"
	"fmt"
	"strings"

	"afterdose/internal/model"
	"afterdose/internal/source/table"
	"afterdose/internal/wall"
)

// logLayouts start with the year, because 03/04 is a different day in different countries.
var logLayouts = []string{"2006-01-02 15:04", "2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02T15:04:05"}

// readLog reads a pen log, a CSV with one dose on each row.
func readLog(body []byte) ([]entry, error) {
	var entries []entry
	var header table.Header
	row := 0
	for cells, err := range table.Rows(body) {
		row++
		if err != nil {
			return nil, err
		}
		if header == nil {
			if header, err = table.Index(cells, "Time", "Units"); err != nil {
				return nil, err
			}
			continue
		}
		if strings.Join(cells, "") == "" {
			continue
		}
		e, err := logEntry(func(name string) string { return header.Cell(cells, name) })
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", row, err)
		}
		if entries = append(entries, e); len(entries) > model.MaxDoses {
			return nil, model.ErrTooManyDoses
		}
	}
	return entries, nil
}

// logEntry reads one row by column name.
func logEntry(cell func(name string) string) (entry, error) {
	at, err := wall.Parse(cell("Time"), logLayouts...)
	if err != nil {
		return entry{}, errors.New("Time must look like 2026-01-31 08:30")
	}
	units, err := table.Number(cell("Units"))
	if err != nil {
		return entry{}, fmt.Errorf("Units: %w", err)
	}
	carbs, err := table.Number(cell("Carbs"))
	if err != nil {
		return entry{}, fmt.Errorf("Carbs: %w", err)
	}
	return entry{time: at, units: units, carbs: carbs, insulin: cell("Insulin"), note: cell("Note")}, nil
}
