package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"afterdose/internal/model"
)

// checkGuards tries what an attacker would.
func checkGuards(t *testing.T, app app, doctor, jane client, patientPath string, day time.Time) {
	t.Run("a sign-in finishes only in the browser that started it", func(t *testing.T) {
		page, _ := startSignIn(t, jane, patientPath, "dexcom")
		for name, browser := range map[string]*http.Client{"no cookie": {}, "another sign-in's cookie": other(t, jane, patientPath)} {
			resp, err := browser.Get(page)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("%s: status %d at %s", name, resp.StatusCode, resp.Request.URL.Path)
			}
		}
	})

	t.Run("wrong passwords lock an email for a while", func(t *testing.T) {
		victim := app.addUser(t, "guess@example.test", "Jane Doe", "patient")
		try := func(password string, want int) {
			t.Helper()
			call[map[string]any](t, client{base: app.base}, http.MethodPost, "/auth/login", model.Credentials{Email: victim.email, Password: password}, want)
		}
		for range 10 {
			try("wrong", http.StatusUnauthorized)
		}
		try(victim.password, http.StatusTooManyRequests)
	})

	t.Run("wrong passwords sent together do not slip past the lock", func(t *testing.T) {
		victim := app.addUser(t, "burst@example.test", "Jane Doe", "patient")
		body, _ := json.Marshal(model.Credentials{Email: victim.email, Password: "wrong"})
		var wg sync.WaitGroup
		var checked atomic.Int32
		for range 40 {
			wg.Go(func() {
				resp, err := http.Post(app.base+"/api/v1/auth/login", "application/json", bytes.NewReader(body))
				if err != nil {
					t.Error(err)
					return
				}
				resp.Body.Close()
				if resp.StatusCode == http.StatusUnauthorized {
					checked.Add(1)
				}
			})
		}
		wg.Wait()
		if checked.Load() != 10 {
			t.Errorf("%d passwords were checked, want 10", checked.Load())
		}
	})

	t.Run("only the patient can start a sign-in, and an unfinished one changes nothing", func(t *testing.T) {
		mine := func() model.Link {
			links := call[model.PatientSummary](t, jane, http.MethodGet, patientPath, nil, http.StatusOK).Links
			return links[slices.IndexFunc(links, func(l model.Link) bool { return l.Source == "dexcom" })]
		}
		call[map[string]string](t, doctor, http.MethodPost, patientPath+"/links/dexcom", model.Consent{Consent: true}, http.StatusForbidden)
		linkSource(t, jane, patientPath, "dexcom")
		startSignIn(t, jane, patientPath, "dexcom")
		if got := mine(); got.Status != model.Linked {
			t.Errorf("link after an unfinished sign-in: %+v", got)
		}
	})

	t.Run("files with impossible doses are refused", func(t *testing.T) {
		carelink := func(units string) []byte {
			return bytes.Replace(exportCSV(day), []byte(",THERAPY,6,"), []byte(",THERAPY,"+units+","), 1)
		}
		late := nightscoutFile(day, map[string]any{"created_at": "9999-12-31T23:59:59Z", "utcOffset": 60, "insulin": 3})
		for _, file := range []struct {
			source string
			body   []byte
		}{
			{"nightscout", late},
			{"carelink", carelink("1e308")},
			{"carelink", carelink("-50")},
			{"nightscout", []byte("[" + strings.Repeat("{},", 1000))},
		} {
			call[map[string]string](t, jane, http.MethodPost, patientPath+"/uploads/"+file.source, file.body, http.StatusBadRequest)
		}
		call[model.PatientSummary](t, jane, http.MethodPost, patientPath+"/uploads/carelink", carelink("6"), http.StatusOK)
	})

	t.Run("a very long line is refused before it is read", func(t *testing.T) {
		got := call[map[string]string](t, jane, http.MethodPost, patientPath+"/uploads/penlog", bytes.Repeat([]byte(","), 10<<20), http.StatusBadRequest)
		if !strings.Contains(got["error"], "too long") {
			t.Errorf("error: %q", got["error"])
		}
	})

	t.Run("a patient who does not exist takes no upload", func(t *testing.T) {
		const nobody = 9999
		call[map[string]string](t, doctor, http.MethodPost, fmt.Sprintf("/patients/%d/uploads/carelink", nobody), exportCSV(day), http.StatusNotFound)
		if rows := app.rows(t, nobody, "carelink"); len(rows) != 0 {
			t.Errorf("rows for nobody: %v", rows)
		}
	})

	t.Run("uploading the same file twice keeps one raw copy", func(t *testing.T) {
		for range 2 {
			call[model.PatientSummary](t, jane, http.MethodPost, patientPath+"/uploads/carelink", exportCSV(day), http.StatusOK)
		}
		if rows := app.rows(t, jane.user.ID, "carelink"); rows["raw_files"] != 1 {
			t.Errorf("rows after two uploads: %v", rows)
		}
	})

	t.Run("an overlay longer than the limit is refused", func(t *testing.T) {
		call[map[string]string](t, jane, http.MethodGet, patientPath+"/overlay?from=2001-01-01&to=2026-01-01", nil, http.StatusBadRequest)
	})

	t.Run("a new password signs the user out everywhere", func(t *testing.T) {
		acct := app.addUser(t, "leaver@example.test", "Jane Doe", "patient")
		old := signIn(t, app.base, acct)
		app.manage(t, "a-new-password", "passwd", acct.email)
		call[map[string]string](t, old, http.MethodGet, "/me", nil, http.StatusUnauthorized)
		signIn(t, app.base, account{email: acct.email, password: "a-new-password"})
	})

	t.Run("deleting a user removes them and their data", func(t *testing.T) {
		acct := app.addUser(t, "gone@example.test", "Jane Doe", "patient")
		gone := signIn(t, app.base, acct)
		call[model.PatientSummary](t, gone, http.MethodPost, fmt.Sprintf("/patients/%d/uploads/carelink", gone.user.ID), exportCSV(day), http.StatusOK)
		app.manage(t, "", "deluser", acct.email)
		call[map[string]string](t, gone, http.MethodGet, "/me", nil, http.StatusUnauthorized)
		if rows := app.rows(t, gone.user.ID, "carelink"); len(rows) != 0 {
			t.Errorf("rows after the user is deleted: %v", rows)
		}
	})

	t.Run("every response carries the security headers", func(t *testing.T) {
		for _, path := range []string{"/", "/api/v1/me"} {
			resp, err := http.Get(app.base + path)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.Header.Get("Content-Security-Policy") == "" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("%s headers: %v", path, resp.Header)
			}
		}
	})
}

// other returns a browser that started a sign-in of its own for CareLink.
func other(t *testing.T, who client, path string) *http.Client {
	t.Helper()
	_, browser := startSignIn(t, who, path, "carelink")
	return browser
}
