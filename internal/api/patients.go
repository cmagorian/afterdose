package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"afterdose/internal/model"
)

const (
	// overlayDays is the default overlay length.
	overlayDays = 14

	// maxDays is the longest overlay.
	maxDays = 400
)

// may reports whether user may see the patient. A clinician sees every patient, a patient only themself.
func may(user model.User, patientID uint) bool {
	return user.Role == model.Clinician || owns(user, patientID)
}

// owns reports whether the patient is user themself.
func owns(user model.User, patientID uint) bool {
	return user.ID == patientID
}

// access checks that user may see the patient in the path and records the access.
func (a *app) access(r *http.Request, user model.User, action string) (uint, error) {
	return a.accessIf(may, r, user, action)
}

// ownAccess checks that user is the patient in the path and records the access.
func (a *app) ownAccess(r *http.Request, user model.User, action string) (uint, error) {
	return a.accessIf(owns, r, user, action)
}

// accessIf checks the patient in the path against allowed and records the access.
func (a *app) accessIf(allowed func(model.User, uint) bool, r *http.Request, user model.User, action string) (uint, error) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid patient id", errBadRequest)
	}
	patientID := uint(id)
	if !allowed(user, patientID) {
		return 0, errForbidden
	}
	if _, err := a.Store.Patient(patientID); err != nil {
		return 0, err
	}
	return patientID, a.Store.Audit(model.Audit{UserID: user.ID, PatientID: patientID, Action: action})
}

// patients lists the patients a user may see, auditing each one.
func (a *app) patients(_ *http.Request, user model.User) ([]model.PatientSummary, error) {
	all, err := a.Store.Summaries()
	seen := []model.PatientSummary{}
	for _, s := range all {
		if may(user, s.Patient.ID) {
			seen = append(seen, s)
			err = errors.Join(err, a.Store.Audit(model.Audit{UserID: user.ID, PatientID: s.Patient.ID, Action: "list"}))
		}
	}
	return seen, err
}

func (a *app) patient(r *http.Request, user model.User) (model.PatientSummary, error) {
	id, err := a.access(r, user, "summary")
	if err != nil {
		return model.PatientSummary{}, err
	}
	return a.Store.Summary(id)
}

func (a *app) overlay(r *http.Request, user model.User) (model.Overlay, error) {
	id, err := a.access(r, user, "overlay")
	if err != nil {
		return model.Overlay{}, err
	}
	span, err := a.span(r)
	if err != nil {
		return model.Overlay{}, err
	}
	if span.From.AddDate(0, 0, maxDays).Before(span.To) {
		return model.Overlay{}, fmt.Errorf("%w: ask for %d days or fewer", errBadRequest, maxDays)
	}
	return a.Store.Overlay(id, span)
}

func (a *app) syncPatient(r *http.Request, user model.User) (model.PatientSummary, error) {
	id, err := a.access(r, user, "sync")
	if err != nil {
		return model.PatientSummary{}, err
	}

	// A failed link records its own reason, so the summary answers either way.

	if err := a.Syncer.Patient(context.WithoutCancel(r.Context()), id); err != nil {
		log.Printf("sync patient %d: %v", id, err)
	}
	return a.Store.Summary(id)
}

// span reads the from and to dates as wall-clock midnights. To defaults to
// tomorrow by the server clock, and from to overlayDays before to.
func (a *app) span(r *http.Request) (model.Span, error) {
	y, m, d := time.Now().Date()
	tomorrow := time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC)
	to, err := dateParam(r, "to", tomorrow)
	if err != nil {
		return model.Span{}, err
	}
	from, err := dateParam(r, "from", to.AddDate(0, 0, -overlayDays))
	if err != nil {
		return model.Span{}, err
	}
	if !from.Before(to) {
		return model.Span{}, fmt.Errorf("%w: from must be before to", errBadRequest)
	}
	return model.Span{From: from, To: to}, nil
}

// dateParam parses a YYYY-MM-DD query parameter, or returns fallback when it is absent.
func dateParam(r *http.Request, name string, fallback time.Time) (time.Time, error) {
	value := r.URL.Query().Get(name)
	if value == "" {
		return fallback, nil
	}
	t, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return t, fmt.Errorf("%w: %s must be YYYY-MM-DD", errBadRequest, name)
	}
	return t, nil
}
