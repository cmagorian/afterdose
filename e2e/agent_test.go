package e2e

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"afterdose/internal/model"
)

// agent is the program a patient runs on their own computer.
type agent struct {
	binary string
	dir    string
	env    []string
}

// buildAgent builds the agent and points it at the fake CareLink.
func buildAgent(t *testing.T, fakes fakes) agent {
	dir := t.TempDir()
	a := agent{binary: filepath.Join(dir, "glucose-agent"), dir: filepath.Join(dir, "state")}
	if out, err := exec.Command("go", "build", "-o", a.binary, "../cmd/agent").CombinedOutput(); err != nil {
		t.Fatalf("build agent: %v\n%s", err, out)
	}
	a.env = append(os.Environ(),
		"AGENT_DIR="+a.dir,
		"AGENT_DIRECTORY_URL="+fakes.URL+"/carelink/directory",
		"AGENT_REPORTS_URL="+fakes.URL+"/carelink",
	)
	return a
}

// run runs one agent command and returns its output and whether it succeeded.
func (a agent) run(stdin string, args ...string) (string, bool) {
	cmd := exec.Command(a.binary, args...)
	cmd.Env, cmd.Stdin = a.env, strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// must runs one agent command that has to succeed.
func (a agent) must(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	out, ok := a.run(stdin, args...)
	if !ok {
		t.Fatalf("agent %s failed: %s", args[0], out)
	}
	return out
}

// loginFile writes a synthetic logindata.json, as the CareLink login script does.
func loginFile(t *testing.T, refreshToken string) string {
	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"token_details":{"country":"us"}}`))
	data, _ := json.Marshal(map[string]string{
		"access_token":  "header." + claims + ".signature",
		"refresh_token": refreshToken,
		"client_id":     "e2e",
	})
	path := filepath.Join(t.TempDir(), "logindata.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// checkAgent walks a patient from connecting their computer to revoking it.
func checkAgent(t *testing.T, app app, fakes fakes, doctor client, day time.Time) {
	home := signIn(t, app.base, app.addUser(t, "agent@example.test", "Agent Patient", "patient"))
	path := fmt.Sprintf("/patients/%d", home.user.ID)
	a := buildAgent(t, fakes)
	overlay := func() model.Overlay {
		return call[model.Overlay](t, home, http.MethodGet, path+dayQuery(day), nil, http.StatusOK)
	}

	t.Run("only the patient can make an agent key, and only for a source with uploads", func(t *testing.T) {
		call[map[string]string](t, doctor, http.MethodPost, path+"/agents/carelink", nil, http.StatusForbidden)
		call[map[string]string](t, home, http.MethodPost, path+"/agents/dexcom", nil, http.StatusBadRequest)
	})

	first := call[model.NewAgentKey](t, home, http.MethodPost, path+"/agents/carelink", nil, http.StatusOK)
	issued := call[model.NewAgentKey](t, home, http.MethodPost, path+"/agents/carelink", nil, http.StatusOK)
	withKey := client{base: app.base, token: issued.Key}

	t.Run("a new agent key replaces the old one", func(t *testing.T) {
		old := client{base: app.base, token: first.Key}
		call[map[string]string](t, old, http.MethodPost, "/agent/uploads", exportCSV(day), http.StatusUnauthorized)
		if agents := overlay().Agents; len(agents) != 1 || !agents[0].LastUsedAt.IsZero() {
			t.Fatalf("agents before the first run: %+v", agents)
		}
	})

	t.Run("an agent key opens nothing but the agent upload", func(t *testing.T) {
		call[map[string]string](t, withKey, http.MethodGet, "/me", nil, http.StatusUnauthorized)
		call[map[string]string](t, withKey, http.MethodGet, path+"/overlay", nil, http.StatusUnauthorized)
		call[map[string]string](t, withKey, http.MethodPost, path+"/uploads/carelink", exportCSV(day), http.StatusUnauthorized)
		call[map[string]string](t, home, http.MethodPost, "/agent/uploads", exportCSV(day), http.StatusUnauthorized)
	})

	t.Run("the agent refuses to send over plain http", func(t *testing.T) {
		if out, ok := a.run(issued.Key, "connect", "http://overlay.example.test"); ok {
			t.Fatalf("connect over http succeeded: %s", out)
		}
	})

	t.Run("the agent fills the chart, and a second run keeps one copy", func(t *testing.T) {
		a.must(t, issued.Key+"\n", "connect", app.base)
		a.must(t, "", "signin", loginFile(t, "fake-agent-refresh-1"))
		for range 2 {
			out := a.must(t, "", "run")
			if strings.Contains(out, issued.Key) || strings.Contains(out, "fake-refresh") || strings.Contains(out, "fake-access") {
				t.Fatal("the agent printed a secret")
			}
		}
		got := overlay()
		if len(got.Doses) != len(fakeDoses) {
			t.Errorf("want %d doses, got %d", len(fakeDoses), len(got.Doses))
		}
		if len(got.Links) != 1 || got.Links[0].Status != model.Uploaded || got.Agents[0].LastUsedAt.IsZero() {
			t.Errorf("links %+v, agents %+v", got.Links, got.Agents)
		}
	})

	t.Run("a note names its dose's insulin", func(t *testing.T) {
		doses := overlay().Doses
		if d := doses[2]; d.Note != manualNote || d.Insulin != "Afrezza" || d.InsulinFrom != model.FromNote {
			t.Errorf("dose with a note: %+v", d)
		}
		if d := doses[1]; d.Note != "" || d.Insulin != "" {
			t.Errorf("dose without a note: %+v", d)
		}
	})

	t.Run("notes are matched loosely, and unclear ones are left alone", func(t *testing.T) {
		at := model.DoseKey{Time: day.Add(12*time.Hour + 15*time.Minute + 20*time.Second), Units: 4}
		for note, want := range map[string]string{
			"fia": "Fiasp", "FIASP 4u": "Fiasp", "afreza": "Afrezza", "tresibba": "Tresiba", "novolg": "NovoLog", "lan": "Lantus", "nlog": "NovoLog", "ins glarg": "Insulin glargine",
			"novolin r": "Novolin R", "Novolin N 12u": "Novolin N", "hum r": "Humulin R", "humilin n": "Humulin N", "Humulin R U-500": "Humulin R U-500", "nph at bed": "Insulin NPH",
			"humalog 75/25": "Humalog Mix 75/25", "NovoLog Mix FlexPen": "NovoLog Mix 70/30", "novolin 70/30": "Novolin 70/30", "reg": "Regular insulin", "regular insulin 5u": "Regular insulin",
			"novolin": "", "humulin, then afr": "", "humalog mix": "", "nov 70/30": "", "regular coke": "", "2 doses apart": "", "glu 210": "", "pro shake": "", "insulin": "",
			"fia + afr": "", "hum": "", "level ok, want a treat": "", "4u": "", "": "",
		} {
			call[map[string]string](t, withKey, http.MethodPost, "/agent/notes", []model.DoseNote{{DoseKey: at, Note: note}}, http.StatusNoContent)
			if d := overlay().Doses[2]; d.Insulin != want || d.Note != note {
				t.Errorf("note %q: want insulin %q, got %q with note %q", note, want, d.Insulin, d.Note)
			}
		}
	})

	t.Run("every insulin is matched by its own name, and has its own code", func(t *testing.T) {
		at := model.DoseKey{Time: day.Add(12*time.Hour + 15*time.Minute + 20*time.Second), Units: 4}
		codes := map[string]string{}
		for _, i := range call[[]model.Insulin](t, home, http.MethodGet, "/insulins", nil, http.StatusOK) {
			if other, taken := codes[i.Code]; taken || i.Code == "" {
				t.Errorf("%s and %s share the code %q", i.Name, other, i.Code)
			}
			codes[i.Code] = i.Name
			call[map[string]string](t, withKey, http.MethodPost, "/agent/notes", []model.DoseNote{{DoseKey: at, Note: i.Name}}, http.StatusNoContent)
			got := overlay()
			if got.Doses[2].Insulin != i.Name {
				t.Errorf("note %q matched %q", i.Name, got.Doses[2].Insulin)
			}
			if !slices.ContainsFunc(got.Stats.Insulins, func(s model.InsulinStats) bool { return s.Insulin == i && s.Doses == 1 }) {
				t.Errorf("no count for %s", i.Name)
			}
		}
	})

	t.Run("a picked insulin beats the note, survives a new report, and can be cleared", func(t *testing.T) {
		pick := func(who client, name string, want int) {
			d := overlay().Doses[2]
			body := model.InsulinChoice{DoseKey: model.DoseKey{Owner: d.Owner, Time: d.Time, Units: d.Units}, Insulin: name}
			call[map[string]string](t, who, http.MethodPut, path+"/doses/insulin", body, want)
		}
		pick(home, "Not An Insulin", http.StatusBadRequest)
		pick(doctor, "Fiasp", http.StatusNoContent)
		a.must(t, "", "run")
		if d := overlay().Doses[2]; d.Insulin != "Fiasp" || d.InsulinFrom != model.FromChoice || d.Note != manualNote {
			t.Errorf("picked dose after a new report: %+v", d)
		}
		pick(home, "", http.StatusNoContent)
		if d := overlay().Doses[2]; d.Insulin != "Afrezza" {
			t.Errorf("dose after clearing the pick: %+v", d)
		}
		gone := model.InsulinChoice{DoseKey: model.DoseKey{Owner: model.Owner{Source: "carelink"}, Time: day, Units: 99}, Insulin: "Fiasp"}
		call[map[string]string](t, home, http.MethodPut, path+"/doses/insulin", gone, http.StatusNotFound)
	})

	t.Run("the agent's state is readable only by its owner", func(t *testing.T) {
		info, err := os.Stat(filepath.Join(a.dir, "state.json"))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("state file: %v %v", info, err)
		}
	})

	t.Run("doses deleted at the source go from the chart", func(t *testing.T) {
		lines := bytes.Split(exportCSV(day), []byte("\n"))
		empty := bytes.Join(slices.DeleteFunc(lines, func(l []byte) bool { return bytes.Contains(l, []byte(" Acting,")) }), []byte("\n"))
		query := strings.TrimPrefix(dayQuery(day), "/overlay")
		call[map[string]string](t, withKey, http.MethodPost, "/agent/uploads"+query, empty, http.StatusNoContent)
		if got := overlay(); len(got.Doses) != 0 {
			t.Fatalf("want no doses, got %d", len(got.Doses))
		}
	})

	t.Run("a refused CareLink sign-in says what to do", func(t *testing.T) {
		fakes.refuse.Store(true)
		defer fakes.refuse.Store(false)
		out, ok := a.run("", "run")
		if ok || !strings.Contains(out, "sign in again") || strings.Contains(out, providerText) {
			t.Fatalf("agent with a refused sign-in: %s", out)
		}
	})

	t.Run("a revoked key stops the agent, and unlinking revokes it and deletes everything", func(t *testing.T) {
		a.must(t, "", "signin", loginFile(t, "fake-agent-refresh-2"))
		call[map[string]string](t, home, http.MethodDelete, path+"/agents/carelink", nil, http.StatusNoContent)
		if out, ok := a.run("", "run"); ok || !strings.Contains(out, "revoked") {
			t.Fatalf("agent with a revoked key: %s", out)
		}
		again := call[model.NewAgentKey](t, home, http.MethodPost, path+"/agents/carelink", nil, http.StatusOK)
		call[map[string]string](t, client{base: app.base, token: again.Key}, http.MethodPost, "/agent/uploads", exportCSV(day), http.StatusNoContent)
		if rows := app.rows(t, home.user.ID, "carelink"); len(rows) != len(model.Owned)-1 {
			t.Fatalf("want rows in every table but glucose before the unlink: %v", rows)
		}
		call[map[string]string](t, home, http.MethodDelete, path+"/links/carelink", nil, http.StatusNoContent)
		if rows := app.rows(t, home.user.ID, "carelink"); len(rows) != 0 {
			t.Errorf("rows after the unlink: %v", rows)
		}
		call[map[string]string](t, client{base: app.base, token: again.Key}, http.MethodPost, "/agent/uploads", exportCSV(day), http.StatusUnauthorized)
	})
}
