package e2e

import (
	"fmt"
	"net/http"
	"testing"

	"afterdose/internal/model"
)

// checkAccess runs the checks every instance must pass, local or deployed.
func checkAccess(t *testing.T, base string, clinician, patient account) {
	anon := client{base: base}
	doctor := signIn(t, base, clinician)
	jane := signIn(t, base, patient)

	t.Run("roles", func(t *testing.T) {
		if doctor.user.Role != model.Clinician || jane.user.Role != model.Patient {
			t.Fatalf("roles: clinician account is %q, patient account is %q", doctor.user.Role, jane.user.Role)
		}
	})

	t.Run("signed out requests are refused", func(t *testing.T) {
		call[map[string]string](t, anon, http.MethodGet, "/me", nil, http.StatusUnauthorized)
		call[map[string]string](t, client{base: base, token: "not-a-token"}, http.MethodGet, "/patients", nil, http.StatusUnauthorized)
	})

	t.Run("wrong password is refused", func(t *testing.T) {
		call[map[string]string](t, anon, http.MethodPost, "/auth/login", model.Credentials{Email: patient.email, Password: "wrong"}, http.StatusUnauthorized)
	})

	t.Run("clinician sees the patient", func(t *testing.T) {
		summaries := call[[]model.PatientSummary](t, doctor, http.MethodGet, "/patients", nil, http.StatusOK)
		if !containsPatient(summaries, jane.user.ID) {
			t.Fatalf("clinician's list has no patient %d", jane.user.ID)
		}
	})

	t.Run("patient sees only themself", func(t *testing.T) {
		summaries := call[[]model.PatientSummary](t, jane, http.MethodGet, "/patients", nil, http.StatusOK)
		if len(summaries) != 1 || summaries[0].Patient.ID != jane.user.ID {
			t.Fatalf("patient's list: %+v", summaries)
		}
		other := fmt.Sprintf("/patients/%d/overlay", jane.user.ID+1)
		call[map[string]string](t, jane, http.MethodGet, other, nil, http.StatusForbidden)
	})

	t.Run("overlay reads for both roles", func(t *testing.T) {
		path := fmt.Sprintf("/patients/%d/overlay", jane.user.ID)
		mine := call[model.Overlay](t, jane, http.MethodGet, path, nil, http.StatusOK)
		theirs := call[model.Overlay](t, doctor, http.MethodGet, path, nil, http.StatusOK)
		if len(mine.Glucose) != len(theirs.Glucose) || len(mine.Doses) != len(theirs.Doses) {
			t.Fatalf("patient and clinician see different overlays")
		}
	})

	t.Run("sync trigger needs the secret", func(t *testing.T) {
		got := status(t, anon, http.MethodPost, "/sync", http.Header{"X-Sync-Secret": {"wrong"}})
		if got != http.StatusUnauthorized {
			t.Fatalf("sync with a wrong secret: status %d", got)
		}
	})

	t.Run("web client is served", func(t *testing.T) {
		resp, err := http.Get(base + "/")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /: status %d", resp.StatusCode)
		}
	})
}

func containsPatient(summaries []model.PatientSummary, id uint) bool {
	for _, s := range summaries {
		if s.Patient.ID == id {
			return true
		}
	}
	return false
}
