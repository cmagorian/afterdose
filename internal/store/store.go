// Package store reads and writes the model structs through GORM.
//
// Two generic helpers do most of the work. list reads any table through a
// scope, and replace swaps any owned table's rows inside a span. Every query
// below is built from them.
package store

import (
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"

	"afterdose/internal/insulin"
	"afterdose/internal/model"
)

// ErrNotFound means the row does not exist.
var ErrNotFound = gorm.ErrRecordNotFound

// Store is the app's database.
type Store struct {
	db *gorm.DB
}

// dialects maps a DATABASE_URL scheme to its driver.
var dialects = map[string]func(dsn string) gorm.Dialector{
	"postgres":   postgres.Open,
	"postgresql": postgres.Open,
	"sqlite":     openSQLite,
}

// openSQLite makes the file readable by its owner alone, because readings and
// doses are stored in it unencrypted.
func openSQLite(dsn string) gorm.Dialector {
	name := strings.TrimPrefix(dsn, "sqlite:")
	path, _, _ := strings.Cut(name, "?")
	if file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		file.Chmod(0o600)
		file.Close()
	}
	return sqlite.Open(name)
}

// quiet logs slow queries and errors with their values left out, so tokens and hashes never reach the log.
var quiet = logger.New(log.New(os.Stderr, "", log.LstdFlags), logger.Config{
	SlowThreshold:             200 * time.Millisecond,
	LogLevel:                  logger.Warn,
	IgnoreRecordNotFoundError: true,
	ParameterizedQueries:      true,
})

// Open connects to dsn, such as "sqlite:overlay.db" or "postgres://...", and migrates every table.
func Open(dsn string, key []byte) (*Store, error) {
	scheme, _, _ := strings.Cut(dsn, ":")
	open, ok := dialects[scheme]
	if !ok {
		return nil, errors.New("store: DATABASE_URL must start with sqlite: or postgres:")
	}
	sec, err := newSecret(key)
	if err != nil {
		return nil, err
	}
	schema.RegisterSerializer("secret", sec)
	db, err := gorm.Open(open(dsn), &gorm.Config{Logger: quiet})
	if err != nil {
		return nil, err
	}
	return &Store{db: db}, db.AutoMigrate(model.Tables...)
}

// list reads every row of T that the scopes select.
func list[T any](db *gorm.DB, scopes ...func(*gorm.DB) *gorm.DB) ([]T, error) {
	rows := []T{}
	return rows, db.Scopes(scopes...).Find(&rows).Error
}

// first reads the one row of T that the scopes select.
func first[T any](db *gorm.DB, scopes ...func(*gorm.DB) *gorm.DB) (T, error) {
	var row T
	return row, db.Scopes(scopes...).First(&row).Error
}

// where is a scope for one condition.
func where(query string, args ...any) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB { return db.Where(query, args...) }
}

// orderBy sorts rows by one column.
func orderBy(column string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB { return db.Order(column) }
}

// within selects one owner's rows inside a span, oldest first.
func within(patientID uint, span model.Span) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Where("patient_id = ? AND time >= ? AND time < ?", patientID, span.From, span.To).Order("time, source")
	}
}

// replace swaps one owner's rows of T inside a span for rows.
func replace[T any](tx *gorm.DB, owner model.Owner, span model.Span, rows []T) error {
	err := tx.Scopes(within(owner.PatientID, span), where("source = ?", owner.Source)).Delete(new(T)).Error
	if err != nil {
		return err
	}
	return tx.CreateInBatches(rows, 500).Error
}

// CreateUser adds a user.
func (s *Store) CreateUser(u *model.User) error {
	return s.db.Create(u).Error
}

// UserByEmail finds a user by email.
func (s *Store) UserByEmail(email string) (model.User, error) {
	return first[model.User](s.db, where("email = ?", email))
}

// CreateSession records a signed-in user.
func (s *Store) CreateSession(sess *model.Session) error {
	return s.db.Create(sess).Error
}

// SessionUser returns the user behind an unexpired session.
func (s *Store) SessionUser(tokenHash string, now time.Time) (model.User, error) {
	sess, err := first[model.Session](s.db, where("token_hash = ? AND expires_at > ?", tokenHash, now))
	if err != nil {
		return model.User{}, err
	}
	return first[model.User](s.db, where("id = ?", sess.UserID))
}

// DeleteSession signs a user out.
func (s *Store) DeleteSession(tokenHash string) error {
	return s.db.Where("token_hash = ?", tokenHash).Delete(&model.Session{}).Error
}

// Patient finds one patient.
func (s *Store) Patient(id uint) (model.User, error) {
	return first[model.User](s.db, where("id = ? AND role = ?", id, model.Patient))
}

// SetPassword replaces a user's password and signs them out everywhere.
func (s *Store) SetPassword(email, hash string) error {
	return s.withUser(email, func(tx *gorm.DB, user model.User) error {
		return errors.Join(endSessions(tx, user), tx.Model(&user).Update("password_hash", hash).Error)
	})
}

// DeleteUser removes a user, their sessions, and all their health data. Audit rows stay.
func (s *Store) DeleteUser(email string) error {
	return s.withUser(email, func(tx *gorm.DB, user model.User) error {
		for _, table := range model.Owned {
			if err := tx.Where("patient_id = ?", user.ID).Delete(table).Error; err != nil {
				return err
			}
		}
		return errors.Join(endSessions(tx, user), tx.Delete(&user).Error)
	})
}

// withUser runs change on the user with this email, in one transaction.
func (s *Store) withUser(email string, change func(tx *gorm.DB, user model.User) error) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		user, err := first[model.User](tx, where("email = ?", email))
		if err != nil {
			return err
		}
		return change(tx, user)
	})
}

func endSessions(tx *gorm.DB, user model.User) error {
	return tx.Where("user_id = ?", user.ID).Delete(&model.Session{}).Error
}

// Summary returns a patient, their links, and their agents.
func (s *Store) Summary(patientID uint) (model.PatientSummary, error) {
	patient, err := s.Patient(patientID)
	if err != nil {
		return model.PatientSummary{}, err
	}
	links, lErr := list[model.Link](s.db, where("patient_id = ?", patientID))
	agents, aErr := list[model.AgentKey](s.db, where("patient_id = ?", patientID))
	return model.PatientSummary{Patient: patient, Links: links, Agents: agents}, errors.Join(lErr, aErr)
}

// Summaries returns every patient and their links.
func (s *Store) Summaries() ([]model.PatientSummary, error) {
	patients, err := list[model.User](s.db, where("role = ?", model.Patient), orderBy("name"))
	summaries := make([]model.PatientSummary, 0, len(patients))
	for _, p := range patients {
		summary, sumErr := s.Summary(p.ID)
		summaries = append(summaries, summary)
		err = errors.Join(err, sumErr)
	}
	return summaries, err
}

// Overlay returns a patient's summary, data, and statistics over one span.
func (s *Store) Overlay(patientID uint, span model.Span) (model.Overlay, error) {
	summary, err := s.Summary(patientID)
	if err != nil {
		return model.Overlay{}, err
	}
	glucose, gErr := list[model.Glucose](s.db, within(patientID, span))
	doses, dErr := list[model.Dose](s.db, within(patientID, span))
	notes, nErr := list[model.DoseNote](s.db, within(patientID, span.Pad(insulin.Reach)))
	choices, cErr := list[model.InsulinChoice](s.db, within(patientID, span.Pad(insulin.Reach)))
	doses = insulin.Distinct(doses)
	insulin.Label(doses, notes, choices, summary.Patient.PenInsulin)
	stats := insulin.Summarize(glucose, doses)
	return model.Overlay{PatientSummary: summary, Span: span, Glucose: glucose, Doses: doses, Stats: stats}, errors.Join(gErr, dErr, nErr, cErr)
}

// atDose selects the rows that point at the same dose as key.
func atDose(key model.DoseKey) func(*gorm.DB) *gorm.DB {
	return where("patient_id = ? AND source = ? AND time = ? AND units = ?", key.PatientID, key.Source, key.Time, key.Units)
}

// SaveNotes stores notes, each replacing the earlier note on the same dose.
func (s *Store) SaveNotes(notes []model.DoseNote) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		for _, n := range notes {
			err := errors.Join(tx.Scopes(atDose(n.DoseKey)).Delete(&model.DoseNote{}).Error, tx.Create(&n).Error)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// SaveChoice stores the insulin a person picked for one of the patient's doses.
func (s *Store) SaveChoice(choice model.InsulinChoice) error {
	if _, err := first[model.Dose](s.db, atDose(choice.DoseKey)); err != nil {
		return err
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		return errors.Join(tx.Scopes(atDose(choice.DoseKey)).Delete(&model.InsulinChoice{}).Error, tx.Create(&choice).Error)
	})
}

// SetPen records the insulin a patient's pen holds.
func (s *Store) SetPen(patientID uint, name string) error {
	return s.db.Model(&model.User{}).Where("id = ?", patientID).Update("pen_insulin", name).Error
}

// StartLink records a sign-in that has begun. A link that already works keeps
// working until the sign-in finishes.
func (s *Store) StartLink(link model.Link) error {
	return s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "patient_id"}, {Name: "source"}},
		DoUpdates: clause.AssignmentColumns([]string{"state", "consent_at"}),
	}).Create(&link).Error
}

// LinkByState finds the link a sign-in callback belongs to.
func (s *Store) LinkByState(source, state string) (model.Link, error) {
	return first[model.Link](s.db, where("source = ? AND state = ? AND state <> ''", source, state))
}

// ActiveLinks lists every link the sync job pulls.
func (s *Store) ActiveLinks() ([]model.Link, error) {
	return list[model.Link](s.db, where("status IN ?", model.Synced))
}

// PatientActiveLinks lists one patient's links the sync job pulls.
func (s *Store) PatientActiveLinks(patientID uint) ([]model.Link, error) {
	return list[model.Link](s.db, where("patient_id = ? AND status IN ?", patientID, model.Synced))
}

// Link finds a patient's link for one source.
func (s *Store) Link(patientID uint, source string) (model.Link, error) {
	return first[model.Link](s.db, where("patient_id = ? AND source = ?", patientID, source))
}

// SaveLink writes a link.
func (s *Store) SaveLink(link *model.Link) error {
	return saveLink(s.db, link)
}

// saveLink creates a new link or updates a stored one. A link deleted meanwhile
// stays deleted, because Select keeps Save from inserting it again.
func saveLink(db *gorm.DB, link *model.Link) error {
	saved := db.Select("*").Save(link)
	if saved.Error == nil && saved.RowsAffected == 0 {
		return ErrNotFound
	}
	return saved.Error
}

// DeleteLink removes a patient's link for one source and everything stored from that source.
// The link goes first, so a sync that is saving either finishes before the rest is deleted or fails.
func (s *Store) DeleteLink(patientID uint, source string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		for _, table := range model.Owned {
			if err := tx.Where("patient_id = ? AND source = ?", patientID, source).Delete(table).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// SaveAgentKey records a key, replacing any earlier key for the same patient and source.
func (s *Store) SaveAgentKey(key *model.AgentKey) error {
	return s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "patient_id"}, {Name: "source"}},
		DoUpdates: clause.AssignmentColumns([]string{"key_hash", "created_at", "last_used_at"}),
	}).Create(key).Error
}

// AgentKey finds the key with this hash.
func (s *Store) AgentKey(keyHash string) (model.AgentKey, error) {
	return first[model.AgentKey](s.db, where("key_hash = ?", keyHash))
}

// TouchAgentKey records that a key was used. A key revoked meanwhile stays revoked.
func (s *Store) TouchAgentKey(key model.AgentKey, now time.Time) error {
	return s.db.Model(&model.AgentKey{}).Where("key_hash = ?", key.KeyHash).Update("last_used_at", now).Error
}

// DeleteAgentKey revokes a patient's key for one source.
func (s *Store) DeleteAgentKey(patientID uint, source string) error {
	return s.db.Where("patient_id = ? AND source = ?", patientID, source).Delete(&model.AgentKey{}).Error
}

// SaveBatch stores one pull and the link state that produced it, in one transaction.
// Rows outside the batch's span are dropped, and rows inside it replace what was
// stored there before, so edits and deletions at the source carry through.
func (s *Store) SaveBatch(link *model.Link, batch model.Batch) error {
	batch = batch.Clip()
	owner := model.Owner{PatientID: link.PatientID, Source: link.Source}
	return s.db.Transaction(func(tx *gorm.DB) error {
		return errors.Join(
			replace(tx, owner, batch.Span, batch.Glucose),
			replace(tx, owner, batch.Span, batch.Doses),
			replaceNotes(tx, owner, batch),
			replaceFiles(tx, batch.Files),
			saveLink(tx, link),
		)
	})
}

// replaceNotes swaps the notes in the batch's span, unless the batch says nothing about notes.
func replaceNotes(tx *gorm.DB, owner model.Owner, batch model.Batch) error {
	if batch.Notes == nil {
		return nil
	}
	return replace(tx, owner, batch.Span, batch.Notes)
}

// replaceFiles stores raw files, each in place of the ones whose span it covers.
func replaceFiles(tx *gorm.DB, files []model.RawFile) error {
	for _, f := range files {
		covered := tx.Where("patient_id = ? AND source = ?", f.PatientID, f.Source).
			Where(clause.Gte{Column: clause.Column{Name: "from"}, Value: f.From}, clause.Lte{Column: clause.Column{Name: "to"}, Value: f.To})
		if err := errors.Join(covered.Delete(&model.RawFile{}).Error, tx.Create(&f).Error); err != nil {
			return err
		}
	}
	return nil
}

// Audit records an access.
func (s *Store) Audit(entry model.Audit) error {
	return s.db.Create(&entry).Error
}
