// Package insulin works out which insulin each dose was and sums up what each one did.
//
// Everything runs inside the app, so no note leaves it.
package insulin

import (
	"regexp"
	"slices"
	"strings"
)

// minShort is the shortest word that can stand for a longer name, such as AFR or FIA.
const minShort = 3

// typos is how many letters may be wrong in a word this long or longer, longest first.
var typos = []struct{ length, allowed int }{{7, 2}, {5, 1}, {0, 0}}

// words splits text into runs of letters, numbers, and ratios such as 70/30.
var words = regexp.MustCompile(`[a-z]+|[0-9]+/[0-9]+|[0-9]+`)

// filler words say nothing about which insulin it was. "Apart" is here because it
// reads as a misspelled aspart.
var filler = set("apart", "insulin", "insulins", "ins", "insul", "u", "unit", "units", "pen",
	"kwikpen", "flexpen", "flextouch", "solostar", "tempo", "penfill", "cartridge", "relion")

// vague words are too short to stand for a name, because they usually mean
// something else, such as GLU for glucose or PRO for protein.
var vague = set("act", "asp", "deg", "det", "gar", "glu", "iso", "mer")

// phrase is one way to write an insulin, split into words.
type phrase struct {
	words   []string
	insulin string
	alone   bool
}

var phrases = allPhrases()

func set(items ...string) map[string]bool {
	s := map[string]bool{}
	for _, item := range items {
		s[item] = true
	}
	return s
}

func allPhrases() []phrase {
	var all []phrase
	for _, p := range catalog {
		for _, text := range append([]string{p.Name}, p.aliases...) {
			all = append(all, phrase{words: split(text), insulin: p.Name, alone: p.alone})
		}
	}
	return all
}

// split returns the words of text that can name an insulin.
func split(text string) []string {
	return slices.DeleteFunc(words.FindAllString(strings.ToLower(text), -1), func(w string) bool { return filler[w] })
}

// Match returns the one insulin a text names, or "" when it names none or could
// mean more than one. A family name alone, such as Humulin, could mean several.
func Match(text string) string {
	note := split(text)
	found := map[string]bool{}
	for at := 0; at < len(note); {
		names, length := longest(note, at)
		for _, name := range names {
			found[name] = true
		}
		at += length
	}
	for name := range found {
		if len(found) == 1 {
			return name
		}
	}
	return ""
}

// longest returns what the longest phrase at one place in a note names, and how
// many words it takes up. A family name with nothing to tell its insulins apart names "".
func longest(note []string, at int) (names []string, length int) {
	length = 1
	for _, first := range denoted(note[at]) {
		name, size := []string{""}, 1
		for _, p := range phrases {
			if p.words[0] != first || !p.fits(note, at) || len(p.words) < size {
				continue
			}
			if len(p.words) > size || name[0] == "" {
				name = nil
			}
			name, size = append(name, p.insulin), len(p.words)
		}
		if size > length {
			names = nil
		}
		if size >= length {
			names, length = append(names, name...), size
		}
	}
	return names, length
}

// fits reports whether the rest of the phrase follows its first word in the note.
func (p phrase) fits(note []string, at int) bool {
	end := at + len(p.words)
	return end <= len(note) && slices.Equal(p.words[1:], note[at+1:end]) && (!p.alone || wholeNote(note, len(p.words)))
}

// wholeNote reports whether a note holds only size words, numbers aside.
func wholeNote(note []string, size int) bool {
	letters := 0
	for _, w := range note {
		if w[0] > '9' {
			letters++
		}
	}
	return letters == size
}

// denoted returns the first words of phrases that a word stands for: the word
// itself, else the words it starts, else the closest misspelled ones.
func denoted(word string) []string {
	var exact, starts, near []string
	best := allowed(word)
	for _, p := range phrases {
		first := p.words[0]
		if p.alone && !(first == word) {
			continue
		}
		switch d := distance(first, word); {
		case first == word:
			exact = append(exact, first)
		case len(word) >= minShort && !vague[word] && strings.HasPrefix(first, word):
			starts = append(starts, first)
		case first[0] == word[0] && d <= best:
			if d < best {
				near = nil
			}
			near, best = append(near, first), d
		}
	}
	for _, options := range [][]string{exact, starts, near} {
		if len(options) > 0 {
			slices.Sort(options)
			return slices.Compact(options)
		}
	}
	return nil
}

func allowed(word string) int {
	return typos[slices.IndexFunc(typos, func(t struct{ length, allowed int }) bool { return len(word) >= t.length })].allowed
}

// distance counts the letters to add, drop, or change to turn a into b.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		diagonal := row[0]
		row[0] = i + 1
		for j := range len(b) {
			change := diagonal
			if a[i] != b[j] {
				change++
			}
			diagonal = row[j+1]
			row[j+1] = min(change, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(b)]
}
