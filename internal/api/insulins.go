package api

import (
	"fmt"
	"net/http"

	"afterdose/internal/insulin"
	"afterdose/internal/model"
)

// insulins lists every insulin the app can name.
func (a *app) insulins(*http.Request, model.User) ([]model.Insulin, error) {
	return insulin.Known, nil
}

// setPen records the insulin a patient's pen holds.
func (a *app) setPen(r *http.Request, user model.User) (noContent, error) {
	id, err := a.access(r, user, "set pen insulin")
	if err != nil {
		return noContent{}, err
	}
	pen, err := decode[model.Pen](r)
	if err != nil {
		return noContent{}, err
	}
	if err := knownOrEmpty(pen.Insulin); err != nil {
		return noContent{}, err
	}
	return noContent{}, a.Store.SetPen(id, pen.Insulin)
}

// chooseInsulin records which insulin one dose was.
func (a *app) chooseInsulin(r *http.Request, user model.User) (noContent, error) {
	id, err := a.access(r, user, "choose insulin")
	if err != nil {
		return noContent{}, err
	}
	choice, err := decode[model.InsulinChoice](r)
	if err != nil {
		return noContent{}, err
	}
	if err := knownOrEmpty(choice.Insulin); err != nil {
		return noContent{}, err
	}
	choice.PatientID = id
	return noContent{}, a.Store.SaveChoice(choice)
}

// knownOrEmpty refuses a name the app does not know. An empty name clears a setting.
func knownOrEmpty(name string) error {
	if _, ok := insulin.Find(name); !ok && name != "" {
		return fmt.Errorf("%w: unknown insulin", errBadRequest)
	}
	return nil
}
