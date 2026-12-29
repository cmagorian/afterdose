// Package model holds the one set of structs that flows through the app.
//
// GORM maps them to tables, encoding/json maps them to the API, and tygo
// generates the web client's TypeScript types from them. A field the client
// must never see carries json:"-". Nothing else reshapes the data.
//
// Every Time field on readings and doses is a wall-clock time: the phone's
// local clock, stored in UTC form with no offset. See package wall.
package model

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"golang.org/x/oauth2"
)

// Role decides what a user may see.
type Role string

const (
	Patient   Role = "patient"
	Clinician Role = "clinician"
)

// User is a patient or a clinician.
type User struct {
	ID           uint      `json:"id" gorm:"primaryKey"`
	CreatedAt    time.Time `json:"createdAt"`
	Email        string    `json:"email" gorm:"uniqueIndex;not null"`
	Name         string    `json:"name"`
	Role         Role      `json:"role" gorm:"not null"`
	PasswordHash string    `json:"-"`

	// PenInsulin is the insulin the patient's pen holds, or "" when unset.
	PenInsulin string `json:"penInsulin"`
}

// Session is a signed-in user. The client holds the token; the store holds its hash.
type Session struct {
	ID        uint      `json:"-" gorm:"primaryKey"`
	CreatedAt time.Time `json:"-"`
	UserID    uint      `json:"-" gorm:"index"`
	TokenHash string    `json:"-" gorm:"uniqueIndex"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// LinkStatus is the state of one patient's authorization for one source.
type LinkStatus string

const (
	Pending  LinkStatus = "pending"
	Linked   LinkStatus = "linked"
	Broken   LinkStatus = "broken"
	Uploaded LinkStatus = "uploaded"
)

// Synced lists the statuses the sync job pulls. An uploaded link has no token.
var Synced = []LinkStatus{Linked, Broken}

// afterUpload maps a link's status to its status after an upload. A link that
// syncs keeps syncing; every other link becomes uploaded.
var afterUpload = map[LinkStatus]LinkStatus{Linked: Linked}

// AfterUpload returns the status a link takes when the patient uploads a file.
func (s LinkStatus) AfterUpload() LinkStatus {
	return cmp.Or(afterUpload[s], Uploaded)
}

// Link is one patient's authorization for one source, or the record of their
// uploads from it. Unset times are left out of the JSON.
type Link struct {
	ID          uint          `json:"id" gorm:"primaryKey"`
	CreatedAt   time.Time     `json:"createdAt"`
	PatientID   uint          `json:"patientId" gorm:"uniqueIndex:idx_link_owner"`
	Source      string        `json:"source" gorm:"uniqueIndex:idx_link_owner"`
	Status      LinkStatus    `json:"status"`
	ConsentAt   time.Time     `json:"consentAt,omitzero" tstype:",optional"`
	LastSyncAt  time.Time     `json:"lastSyncAt,omitzero" tstype:",optional"`
	DataThrough time.Time     `json:"dataThrough,omitzero" tstype:",optional"`
	Error       string        `json:"error"`
	State       string        `json:"-" gorm:"index"`
	Token       *oauth2.Token `json:"-" gorm:"serializer:secret;type:text"`
}

// AgentKey lets the agent on a patient's computer send one source's files and
// do nothing else. The agent holds the key; the store holds its hash.
type AgentKey struct {
	ID         uint      `json:"-" gorm:"primaryKey"`
	CreatedAt  time.Time `json:"createdAt"`
	PatientID  uint      `json:"-" gorm:"uniqueIndex:idx_agent_owner"`
	Source     string    `json:"source" gorm:"uniqueIndex:idx_agent_owner"`
	KeyHash    string    `json:"-" gorm:"uniqueIndex"`
	LastUsedAt time.Time `json:"lastUsedAt,omitzero" tstype:",optional"`
}

// Owner ties a row to its patient and the source it came from.
type Owner struct {
	PatientID uint   `json:"-" gorm:"index:,composite:owned,priority:1"`
	Source    string `json:"source" gorm:"index:,composite:owned,priority:2"`
}

// Glucose is one sensor reading.
type Glucose struct {
	ID       uint `json:"-" gorm:"primaryKey"`
	Owner    `gorm:"embedded" tstype:",extends"`
	RecordID string    `json:"-"`
	Time     time.Time `json:"t" gorm:"index:,composite:owned,priority:3"`
	MgDL     int       `json:"mgdl"`
	Trend    string    `json:"trend"`
}

// How an insulin works. A dose's kind uses the same words.
const (
	Inhaled            = "Inhaled"
	RapidActing        = "Rapid Acting"
	ShortActing        = "Short Acting"
	IntermediateActing = "Intermediate Acting"
	LongActing         = "Long Acting"
	Premixed           = "Premixed"
)

// Insulin is one brand and how it works. Code is its short form on the chart.
// Name and Code are "" when only the action is known.
type Insulin struct {
	Name   string `json:"name"`
	Code   string `json:"code"`
	Action string `json:"action"`
}

// InsulinFrom says how the app knows a dose's insulin.
type InsulinFrom string

const (
	FromChoice InsulinFrom = "choice"
	FromSource InsulinFrom = "source"
	FromNote   InsulinFrom = "note"
	FromPen    InsulinFrom = "pen"
)

// Dose is one insulin dose or prime. Note, Insulin, and InsulinFrom are worked
// out on each read, so a better match applies to old doses too.
type Dose struct {
	ID               uint `json:"-" gorm:"primaryKey"`
	Owner            `gorm:"embedded" tstype:",extends"`
	Time             time.Time `json:"t" gorm:"index:,composite:owned,priority:3"`
	Units            float64   `json:"units"`
	Kind             string    `json:"kind"`
	Prime            bool      `json:"prime"`
	Manual           bool      `json:"manual"`
	CarbsG           float64   `json:"carbsG"`
	RecommendedUnits float64   `json:"recommendedUnits"`

	// Stated is the insulin as the source wrote it, or "" when it named none.
	Stated string `json:"-"`

	Note        string      `json:"note" gorm:"-"`
	Insulin     string      `json:"insulin" gorm:"-"`
	InsulinFrom InsulinFrom `json:"insulinFrom" gorm:"-"`
}

// DoseKey points at a dose by what the patient logged. It outlives the dose's
// row, which every new report replaces.
type DoseKey struct {
	Owner `gorm:"embedded" tstype:",extends"`
	Time  time.Time `json:"t" gorm:"index:,composite:owned,priority:3"`
	Units float64   `json:"units"`
}

// DoseNote is the note a patient typed on a dose.
type DoseNote struct {
	ID      uint `json:"-" gorm:"primaryKey"`
	DoseKey `gorm:"embedded" tstype:",extends"`
	Note    string `json:"note" gorm:"serializer:secret;type:text"`
}

// InsulinChoice is the insulin a person picked for a dose. An empty one clears the pick.
type InsulinChoice struct {
	ID      uint `json:"-" gorm:"primaryKey"`
	DoseKey `gorm:"embedded" tstype:",extends"`
	Insulin string `json:"insulin"`
}

// Pen names the insulin a patient's pen holds. An empty one clears it.
type Pen struct {
	Insulin string `json:"insulin"`
}

// RawFile is a source payload kept as received, so a fixed parser can re-read it.
type RawFile struct {
	ID        uint      `json:"-" gorm:"primaryKey"`
	CreatedAt time.Time `json:"-"`
	Owner     `gorm:"embedded" tstype:",extends"`
	From      time.Time `json:"-"`
	To        time.Time `json:"-"`
	Body      []byte    `json:"-" gorm:"serializer:secret;type:text"`
}

// Audit records who touched which patient's data.
type Audit struct {
	ID        uint      `json:"-" gorm:"primaryKey"`
	CreatedAt time.Time `json:"-"`
	UserID    uint      `json:"-" gorm:"index"`
	PatientID uint      `json:"-" gorm:"index"`
	Action    string    `json:"-"`
}

// Owned lists every struct that belongs to one patient and one source. Unlinking
// the source deletes their rows, the link's first.
var Owned = []any{&Link{}, &AgentKey{}, &Glucose{}, &Dose{}, &DoseNote{}, &InsulinChoice{}, &RawFile{}}

// Tables lists every struct the store migrates.
var Tables = append([]any{&User{}, &Session{}, &Audit{}}, Owned...)

// Span is the half-open time range [From, To).
type Span struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// Split cuts the span into consecutive pieces no longer than size.
func (s Span) Split(size time.Duration) []Span {
	var pieces []Span
	for from := s.From; from.Before(s.To); from = from.Add(size) {
		pieces = append(pieces, Span{From: from, To: Earlier(from.Add(size), s.To)})
	}
	return pieces
}

// Contains reports whether t falls inside the span.
func (s Span) Contains(t time.Time) bool {
	return !t.Before(s.From) && t.Before(s.To)
}

// DaySpan covers every wall-clock day that times touch, or is empty for no times.
func DaySpan(times ...time.Time) Span {
	if len(times) == 0 {
		return Span{}
	}
	day := 24 * time.Hour
	first, last := slices.MinFunc(times, time.Time.Compare), slices.MaxFunc(times, time.Time.Compare)
	return Span{From: first.Truncate(day), To: last.Truncate(day).Add(day)}
}

// Pad widens the span by d on both sides. A source that queries by UTC pads
// by a day, so every wall-clock reading inside the span comes back.
func (s Span) Pad(d time.Duration) Span {
	return Span{From: s.From.Add(-d), To: s.To.Add(d)}
}

// Limits on what one file can hold. A larger dose or an odd date is a mistake in the file.
const (
	MaxDoses = 20000
	maxUnits = 300
	maxCarbs = 2000
)

// ErrTooManyDoses refuses a file with more than MaxDoses doses.
var ErrTooManyDoses = fmt.Errorf("the file has more than %d doses", MaxDoses)

// earliest is the oldest time a dose can have.
var earliest = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// Batch is one pull from one source over one span. Notes replace the stored ones
// in the span, and nil Notes leave them as they are.
type Batch struct {
	Span    `tstype:",extends"`
	Glucose []Glucose
	Doses   []Dose
	Notes   []DoseNote
	Files   []RawFile
}

// Latest returns the newest reading or dose time in the batch, or the zero time.
func (b Batch) Latest() time.Time {
	times := []time.Time{{}}
	for _, g := range b.Glucose {
		times = append(times, g.Time)
	}
	for _, d := range b.Doses {
		times = append(times, d.Time)
	}
	return slices.MaxFunc(times, time.Time.Compare)
}

// Over sets the span the batch and its files cover.
func (b Batch) Over(span Span) Batch {
	b.Span = span
	b.Files = slices.Clone(b.Files)
	for i := range b.Files {
		b.Files[i].From, b.Files[i].To = span.From, span.To
	}
	return b
}

// Clip drops readings and doses that fall outside the batch's span.
func (b Batch) Clip() Batch {
	b.Glucose = keep(b.Glucose, func(g Glucose) bool { return b.Contains(g.Time) })
	b.Doses = keep(b.Doses, func(d Dose) bool { return b.Contains(d.Time) })
	if b.Notes != nil {
		b.Notes = keep(b.Notes, func(n DoseNote) bool { return b.Contains(n.Time) })
	}
	return b
}

// Check refuses doses no pen could give. now is a wall-clock time, and a phone
// can run up to a day ahead of it.
func (b Batch) Check(now time.Time) error {
	if len(b.Doses) > MaxDoses {
		return ErrTooManyDoses
	}
	possible := Span{From: earliest, To: now.Add(48 * time.Hour)}
	for i, d := range b.Doses {
		if !possible.Contains(d.Time) {
			return fmt.Errorf("dose %d: the date is out of range", i+1)
		}
		if !within(d.Units, maxUnits) || !within(d.RecommendedUnits, maxUnits) || !within(d.CarbsG, maxCarbs) {
			return fmt.Errorf("dose %d: the amount is out of range", i+1)
		}
	}
	return nil
}

// within reports whether an amount is from 0 to most. NaN is not.
func within(amount, most float64) bool { return amount >= 0 && amount <= most }

// SourceInfo describes one source to the client. Linkable means the app holds
// an OAuth client for it; Sandbox means its data is made up by the provider for testing.
type SourceInfo struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Linkable bool   `json:"linkable"`
	Files    Files  `json:"files"`
	Sandbox  bool   `json:"sandbox"`
}

// Files describes the exported file a source reads. Accept is its extension, or
// "" when the source reads none. Agent means a patient's computer can send it.
type Files struct {
	Accept string `json:"accept"`
	Hint   string `json:"hint"`
	Agent  bool   `json:"agent"`
}

// PatientSummary is a patient and the state of their links and agents.
type PatientSummary struct {
	Patient User       `json:"patient"`
	Links   []Link     `json:"links"`
	Agents  []AgentKey `json:"agents"`
}

// Stats sums up one span. DoseDays counts the days with at least one dose.
type Stats struct {
	Glucose  GlucoseStats   `json:"glucose"`
	DoseDays int            `json:"doseDays"`
	Insulins []InsulinStats `json:"insulins"`
}

// GlucoseStats sums up the readings. In range is 70 to 180 mg/dL.
type GlucoseStats struct {
	Readings       int     `json:"readings"`
	MeanMgDL       float64 `json:"meanMgdl"`
	LowPercent     float64 `json:"lowPercent"`
	InRangePercent float64 `json:"inRangePercent"`
	HighPercent    float64 `json:"highPercent"`
}

// InsulinStats sums up the doses of one insulin.
type InsulinStats struct {
	Insulin     `tstype:",extends"`
	Doses       int        `json:"doses"`
	MeanUnits   float64    `json:"meanUnits"`
	UnitsPerDay float64    `json:"unitsPerDay"`
	Response    []Response `json:"response"`
}

// Response is the glucose change some hours after a dose. Alone covers doses
// with no carbs and no other dose close by; Mixed covers the rest.
type Response struct {
	Hours int    `json:"hours"`
	Alone Change `json:"alone"`
	Mixed Change `json:"mixed"`
}

// Change is an average glucose change and the number of doses behind it.
type Change struct {
	Doses int     `json:"doses"`
	MgDL  float64 `json:"mgdl"`
}

// Overlay is the chart: a patient summary plus their data over one span.
type Overlay struct {
	PatientSummary `tstype:",extends"`
	Span           `tstype:",extends"`
	Glucose        []Glucose `json:"glucose"`
	Doses          []Dose    `json:"doses"`
	Stats          Stats     `json:"stats"`
}

// keep returns the rows that pass ok.
func keep[T any](rows []T, ok func(T) bool) []T {
	kept := []T{}
	for _, row := range rows {
		if ok(row) {
			kept = append(kept, row)
		}
	}
	return kept
}

// Earlier returns the earlier of two times.
func Earlier(a, b time.Time) time.Time {
	return slices.MinFunc([]time.Time{a, b}, time.Time.Compare)
}

// Later returns the later of two times.
func Later(a, b time.Time) time.Time {
	return slices.MaxFunc([]time.Time{a, b}, time.Time.Compare)
}

// Credentials is the login request.
type Credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Login is the session a successful sign-in returns.
type Login struct {
	Token   string `json:"token"`
	Session `tstype:",extends"`
	User    User `json:"user"`
}

// NewAgentKey is a key at the moment it is made. Key is shown once.
type NewAgentKey struct {
	Key      string `json:"key"`
	AgentKey `tstype:",extends"`
}

// Consent is the patient's agreement to link a source.
type Consent struct {
	Consent bool `json:"consent"`
}

// AuthURL is where the patient signs in to a source.
type AuthURL struct {
	URL string `json:"url"`
}
