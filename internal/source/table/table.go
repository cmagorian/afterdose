// Package table reads the rows of an exported table by column name.
package table

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// digits are masked in errors, so no dose reaches a log.
var digits = regexp.MustCompile(`[0-9]`)

// maxLine is the longest line a table can have, in bytes.
const maxLine = 64 << 10

// Rows reads a CSV one row at a time, so a large file never sits in memory as
// cells. It stops at the first error.
func Rows(body []byte) iter.Seq2[[]string, error] {
	return func(yield func([]string, error) bool) {
		for line := range bytes.Lines(body) {
			if len(line) > maxLine {
				yield(nil, errors.New("a line is too long"))
				return
			}
		}
		reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(body, []byte("\uFEFF"))))
		reader.FieldsPerRecord = -1
		for {
			cells, err := reader.Read()
			if err == io.EOF {
				return
			}
			if err != nil {
				yield(nil, errors.New("the file is not a CSV"))
				return
			}
			if !yield(cells, nil) {
				return
			}
		}
	}
}

// Header maps column names to positions. Letter case does not matter.
type Header map[string]int

// Index reads a header row and fails on any missing required column.
func Index(cells []string, required ...string) (Header, error) {
	header := Header{}
	for i, name := range cells {
		header[key(name)] = i
	}
	var missing []string
	for _, name := range required {
		if _, ok := header[key(name)]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("the header is missing columns %q", missing)
	}
	return header, nil
}

// Cell returns the trimmed cell under name, or "" when the row or the header lacks it.
func (h Header) Cell(cells []string, name string) string {
	i, ok := h[key(name)]
	if !ok || i >= len(cells) {
		return ""
	}
	return strings.TrimSpace(cells[i])
}

func key(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// Number parses a cell. An empty cell is 0.
func Number(cell string) (float64, error) {
	if cell == "" {
		return 0, nil
	}
	f, err := strconv.ParseFloat(cell, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("%q is not a number (digits shown as 9)", digits.ReplaceAllString(cell, "9"))
	}
	return f, nil
}
