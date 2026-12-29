package e2e

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"afterdose/internal/model"
	"afterdose/internal/wall"
)

// TestLocal builds the binary, runs it against the fake sources, and walks a
// patient from sign-in to a merged chart.
func TestLocal(t *testing.T) {
	day := wall.Of(time.Now()).Truncate(24 * time.Hour).Add(-24 * time.Hour)
	fakes := fakeProviders(t, day)
	app := startApp(t, fakes.URL)

	clinician := app.addUser(t, "clinician@example.test", "Dr Test", "clinician")
	patient := app.addUser(t, "jane@example.test", "Jane Doe", "patient")
	other := app.addUser(t, "other@example.test", "Other Patient", "patient")

	checkAccess(t, app.base, clinician, patient)

	jane := signIn(t, app.base, patient)
	doctor := signIn(t, app.base, clinician)
	patientPath := fmt.Sprintf("/patients/%d", jane.user.ID)

	t.Run("linking needs consent", func(t *testing.T) {
		call[map[string]string](t, jane, http.MethodPost, patientPath+"/links/dexcom", model.Consent{}, http.StatusBadRequest)
	})

	for _, source := range []string{"dexcom", "carelink"} {
		t.Run("link "+source, func(t *testing.T) { linkSource(t, jane, patientPath, source) })
	}

	t.Run("sync marks both links linked", func(t *testing.T) {
		summary := call[model.PatientSummary](t, jane, http.MethodPost, patientPath+"/sync", nil, http.StatusOK)
		for _, link := range summary.Links {
			if link.Status != model.Linked || link.Error != "" || link.DataThrough.IsZero() {
				t.Errorf("%s link after sync: status %q, error %q, data through %v", link.Source, link.Status, link.Error, link.DataThrough)
			}
		}
		if len(summary.Links) != 2 {
			t.Fatalf("want 2 links, got %d", len(summary.Links))
		}
	})

	t.Run("overlay lines up glucose and doses", func(t *testing.T) {
		overlay := call[model.Overlay](t, doctor, http.MethodGet, patientPath+dayQuery(day), nil, http.StatusOK)
		if len(overlay.Glucose) != 288 {
			t.Errorf("want 288 readings for the day, got %d", len(overlay.Glucose))
		}
		if len(overlay.Doses) != len(fakeDoses) {
			t.Fatalf("want %d doses, got %d: %+v", len(fakeDoses), len(overlay.Doses), overlay.Doses)
		}
		meal := overlay.Doses[1]
		if meal.Units != 6 || meal.CarbsG != 45 || meal.Prime || !meal.Time.Equal(day.Add(7*time.Hour+30*time.Minute)) {
			t.Errorf("meal dose: %+v", meal)
		}
		if !hasReadingAt(overlay.Glucose, meal.Time) {
			t.Errorf("no glucose reading at the meal dose's time %v", meal.Time)
		}
		if !overlay.Doses[0].Prime || !overlay.Doses[2].Manual || overlay.Doses[3].Kind != "Long Acting" {
			t.Errorf("dose flags: %+v", overlay.Doses)
		}
	})

	t.Run("the pen's insulin fills in pen doses of its kind", func(t *testing.T) {
		call[map[string]string](t, jane, http.MethodPut, patientPath+"/pen", model.Pen{Insulin: "Not An Insulin"}, http.StatusBadRequest)
		call[map[string]string](t, jane, http.MethodPut, patientPath+"/pen", model.Pen{Insulin: "Fiasp"}, http.StatusNoContent)
		doses := call[model.Overlay](t, jane, http.MethodGet, patientPath+dayQuery(day), nil, http.StatusOK).Doses
		if doses[1].Insulin != "Fiasp" || doses[1].InsulinFrom != model.FromPen || doses[2].Insulin != "" || doses[3].Insulin != "" {
			t.Errorf("doses with a pen insulin: %+v", doses)
		}
	})

	t.Run("statistics cover glucose and each insulin", func(t *testing.T) {
		stats := call[model.Overlay](t, doctor, http.MethodGet, patientPath+dayQuery(day), nil, http.StatusOK).Stats
		glucose := stats.Glucose
		if glucose.Readings != 288 || !about(glucose.MeanMgDL, 157.5) || !about(glucose.InRangePercent, 100*17.0/24) || !about(glucose.HighPercent, 100*7.0/24) || glucose.LowPercent != 0 {
			t.Errorf("glucose: %+v", glucose)
		}
		if stats.DoseDays != 1 || len(stats.Insulins) != 3 {
			t.Fatalf("insulins: %+v", stats)
		}
		by := map[string]model.InsulinStats{}
		for _, i := range stats.Insulins {
			by[i.Name+"/"+i.Action] = i
		}
		meal := by["Fiasp/Rapid Acting"]
		if meal.Doses != 1 || meal.MeanUnits != 6 || meal.UnitsPerDay != 6 || meal.Response[1].Mixed != (model.Change{Doses: 1, MgDL: 10}) || meal.Response[1].Alone.Doses != 0 {
			t.Errorf("meal insulin: %+v", meal)
		}
		alone := by["/Rapid Acting"]
		if len(alone.Response) != 4 || alone.Response[3].Alone != (model.Change{Doses: 1, MgDL: 20}) || alone.Response[3].Mixed.Doses != 0 {
			t.Errorf("unidentified insulin: %+v", alone)
		}
		if long := by["/Long Acting"]; long.Doses != 1 || len(long.Response) != 0 {
			t.Errorf("long-acting insulin: %+v", long)
		}
	})

	t.Run("a second sync keeps one copy of every dose", func(t *testing.T) {
		call[model.PatientSummary](t, jane, http.MethodPost, patientPath+"/sync", nil, http.StatusOK)
		recent := call[model.Overlay](t, jane, http.MethodGet, patientPath+"/overlay", nil, http.StatusOK)
		if len(recent.Doses) != len(fakeDoses) {
			t.Errorf("recent doses after a second sync: %d", len(recent.Doses))
		}
		old := call[model.Overlay](t, jane, http.MethodGet, patientPath+dayQuery(day.AddDate(0, 0, -oldDoseDaysBefore)), nil, http.StatusOK)
		if len(old.Doses) != 1 {
			t.Errorf("want one copy of the old dose, got %d", len(old.Doses))
		}
	})

	t.Run("sources says what each one can link and read", func(t *testing.T) {
		got := call[[]model.SourceInfo](t, jane, http.MethodGet, "/sources", nil, http.StatusOK)
		type brief struct {
			name            string
			linkable, agent bool
			accept          string
		}
		want := []brief{{"carelink", true, true, ".csv"}, {"dexcom", true, false, ""}, {"nightscout", false, false, ".json"}, {"penlog", false, false, ".csv"}, {"tidepool", false, false, ".json"}}
		seen := []brief{}
		for _, s := range got {
			seen = append(seen, brief{s.Name, s.Linkable, s.Files.Agent, s.Files.Accept})
		}
		if !slices.Equal(seen, want) {
			t.Fatalf("sources: %+v", got)
		}
	})

	otherPath := fmt.Sprintf("/patients/%d", signIn(t, app.base, other).user.ID)

	t.Run("an uploaded CareLink export fills the chart once", func(t *testing.T) {
		for range 2 {
			call[model.PatientSummary](t, doctor, http.MethodPost, otherPath+"/uploads/carelink", exportCSV(day), http.StatusOK)
		}
		overlay := call[model.Overlay](t, doctor, http.MethodGet, otherPath+dayQuery(day), nil, http.StatusOK)
		if len(overlay.Doses) != len(fakeDoses) {
			t.Errorf("want %d doses after two uploads, got %d", len(fakeDoses), len(overlay.Doses))
		}
		old := call[model.Overlay](t, doctor, http.MethodGet, otherPath+dayQuery(day.AddDate(0, 0, -oldDoseDaysBefore)), nil, http.StatusOK)
		if len(old.Doses) != 1 {
			t.Errorf("want one copy of the old dose after two uploads, got %d", len(old.Doses))
		}
		link := overlay.Links[0]
		if len(overlay.Links) != 1 || link.Status != model.Uploaded || !link.DataThrough.Equal(day.Add(22*time.Hour)) {
			t.Errorf("links after upload: %+v", overlay.Links)
		}
	})

	t.Run("a sync leaves an uploaded link alone", func(t *testing.T) {
		summary := call[model.PatientSummary](t, doctor, http.MethodPost, otherPath+"/sync", nil, http.StatusOK)
		if link := summary.Links[0]; link.Status != model.Uploaded || link.Error != "" {
			t.Errorf("uploaded link after sync: %+v", link)
		}
	})

	t.Run("uploads refuse bad files, other patients, and sources without uploads", func(t *testing.T) {
		call[map[string]string](t, doctor, http.MethodPost, otherPath+"/uploads/carelink", []byte("not,a,carelink,export\n"), http.StatusBadRequest)
		call[map[string]string](t, doctor, http.MethodPost, otherPath+"/uploads/dexcom", exportCSV(day), http.StatusBadRequest)
		call[map[string]string](t, jane, http.MethodPost, otherPath+"/uploads/carelink", exportCSV(day), http.StatusForbidden)
	})

	t.Run("a patient cannot set another patient's insulin", func(t *testing.T) {
		call[map[string]string](t, jane, http.MethodPut, otherPath+"/pen", model.Pen{Insulin: "Fiasp"}, http.StatusForbidden)
		call[map[string]string](t, jane, http.MethodPut, otherPath+"/doses/insulin", model.InsulinChoice{Insulin: "Fiasp"}, http.StatusForbidden)
	})

	t.Run("unset times stay out of the JSON", func(t *testing.T) {
		call[model.AuthURL](t, signIn(t, app.base, other), http.MethodPost, otherPath+"/links/dexcom", model.Consent{Consent: true}, http.StatusOK)
		raw := call[json.RawMessage](t, doctor, http.MethodGet, otherPath, nil, http.StatusOK)
		if bytes.Contains(raw, []byte("0001-01-01")) {
			t.Fatalf("summary with a pending link carries a year-1 time: %s", raw)
		}
	})

	t.Run("nightly trigger answers at once and syncs in the background", func(t *testing.T) {
		before := call[model.PatientSummary](t, jane, http.MethodGet, patientPath, nil, http.StatusOK)
		got := status(t, client{base: app.base}, http.MethodPost, "/sync", http.Header{"X-Sync-Secret": {app.syncSecret}})
		if got != http.StatusAccepted {
			t.Fatalf("sync trigger: status %d", got)
		}
		waitFor(t, "every link to sync again", func() bool {
			after := call[model.PatientSummary](t, jane, http.MethodGet, patientPath, nil, http.StatusOK)
			return !slices.ContainsFunc(after.Links, func(l model.Link) bool {
				i := slices.IndexFunc(before.Links, func(b model.Link) bool { return b.Source == l.Source })
				return !l.LastSyncAt.After(before.Links[i].LastSyncAt)
			})
		})
	})

	t.Run("a clinician cannot unlink a patient's source", func(t *testing.T) {
		before := app.rows(t, jane.user.ID, "carelink")
		call[map[string]string](t, doctor, http.MethodDelete, patientPath+"/links/carelink", nil, http.StatusForbidden)
		if after := app.rows(t, jane.user.ID, "carelink"); len(before) == 0 || !maps.Equal(after, before) {
			t.Errorf("rows after a refused unlink: %v, want %v", after, before)
		}
	})

	t.Run("unlinking deletes that source's data and nothing else", func(t *testing.T) {
		call[map[string]string](t, jane, http.MethodDelete, patientPath+"/links/carelink", nil, http.StatusNoContent)
		overlay := call[model.Overlay](t, jane, http.MethodGet, patientPath+dayQuery(day), nil, http.StatusOK)
		if len(overlay.Links) != 1 || overlay.Links[0].Source != "dexcom" {
			t.Errorf("links after unlink: %+v", overlay.Links)
		}
		if len(overlay.Doses) != 0 || len(overlay.Glucose) != 288 {
			t.Errorf("after unlinking CareLink: %d doses, %d readings", len(overlay.Doses), len(overlay.Glucose))
		}
		theirs := call[model.Overlay](t, doctor, http.MethodGet, otherPath+dayQuery(day), nil, http.StatusOK)
		if len(theirs.Doses) != len(fakeDoses) {
			t.Errorf("another patient has %d doses after the unlink, want %d", len(theirs.Doses), len(fakeDoses))
		}
	})

	checkAgent(t, app, fakes, doctor, day)
	checkPens(t, app, day)

	t.Run("a refused refresh shows a reason without the provider's text", func(t *testing.T) {
		fakes.refuse.Store(true)
		defer fakes.refuse.Store(false)
		summary := call[model.PatientSummary](t, jane, http.MethodPost, patientPath+"/sync", nil, http.StatusOK)
		link := summary.Links[0]
		if link.Status != model.Broken || !strings.Contains(link.Error, "Link this source again") || strings.Contains(link.Error, providerText) {
			t.Fatalf("link after a refused refresh: status %q, error %q", link.Status, link.Error)
		}
	})

	t.Run("a sync that is running cannot bring back an unlinked source", func(t *testing.T) {
		linkSource(t, jane, patientPath, "dexcom")
		fakes.hold.Store(true)
		finished := make(chan int, 1)
		go func() { finished <- status(t, jane, http.MethodPost, patientPath+"/sync", nil) }()
		select {
		case <-fakes.arrived:
		case <-time.After(10 * time.Second):
			t.Fatal("the sync never asked for glucose")
		}
		call[map[string]string](t, jane, http.MethodDelete, patientPath+"/links/dexcom", nil, http.StatusNoContent)
		fakes.hold.Store(false)
		close(fakes.release)
		if got := <-finished; got != http.StatusOK {
			t.Errorf("sync during an unlink: status %d", got)
		}
		if rows := app.rows(t, jane.user.ID, "dexcom"); len(rows) != 0 {
			t.Errorf("rows after the unlink: %v", rows)
		}
	})

	checkGuards(t, app, doctor, jane, patientPath, day)
}

// startSignIn asks for a source's sign-in page and returns it with the browser that asked.
func startSignIn(t *testing.T, who client, path, source string) (string, *http.Client) {
	t.Helper()
	resp := send(t, who, http.MethodPost, path+"/links/"+source, model.Consent{Consent: true}, nil)
	defer resp.Body.Close()
	var page model.AuthURL
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("start %s sign-in: status %d, %v", source, resp.StatusCode, err)
	}
	jar, _ := cookiejar.New(nil)
	jar.SetCookies(resp.Request.URL, resp.Cookies())
	return page.URL, &http.Client{Jar: jar}
}

// linkSource links one source the way a patient's browser does.
func linkSource(t *testing.T, who client, path, source string) {
	t.Helper()
	page, browser := startSignIn(t, who, path, source)
	resp, err := browser.Get(page)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Request.URL.Query().Get("linked"); got != source {
		t.Fatalf("sign-in ended at %s, want ?linked=%s", resp.Request.URL, source)
	}
}

// about reports whether two averages agree past rounding.
func about(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// dayQuery asks the overlay for the one wall-clock day that starts at day.
func dayQuery(day time.Time) string {
	return fmt.Sprintf("/overlay?from=%s&to=%s", day.Format(time.DateOnly), day.AddDate(0, 0, 1).Format(time.DateOnly))
}

// waitFor polls done until it holds, for up to 10 seconds.
func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for range 100 {
		if done() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func hasReadingAt(glucose []model.Glucose, at time.Time) bool {
	for _, g := range glucose {
		if g.Time.Equal(at) {
			return true
		}
	}
	return false
}

// app is a running overlay binary.
type app struct {
	binary     string
	env        []string
	base       string
	database   string
	syncSecret string
}

// startApp builds the binary and serves it on a free port, wired to the fake sources.
func startApp(t *testing.T, fakes string) app {
	dir := t.TempDir()
	binary := filepath.Join(dir, "overlay")
	build := exec.Command("go", "build", "-o", binary, "../cmd/overlay")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	port := freePort(t)
	a := app{binary: binary, base: "http://127.0.0.1:" + port, database: filepath.Join(dir, "overlay.db"), syncSecret: random(t)}
	a.env = append(os.Environ(),
		"ADDR=127.0.0.1:"+port,
		"BASE_URL="+a.base,
		"DATABASE_URL=sqlite:"+a.database,
		"SECRET_KEY="+random(t),
		"SYNC_SECRET="+a.syncSecret,
	)
	for _, prefix := range []string{"DEXCOM", "CARELINK"} {
		root := fakes + "/" + map[string]string{"DEXCOM": "dexcom", "CARELINK": "carelink"}[prefix]
		a.env = append(a.env,
			prefix+"_CLIENT_ID=e2e",
			prefix+"_CLIENT_SECRET=e2e",
			prefix+"_AUTH_URL="+root+"/login",
			prefix+"_TOKEN_URL="+root+"/token",
			prefix+"_API_URL="+root,
			prefix+"_PROFILE_URL="+root+"/profile",
			prefix+"_SCOPES=offline_access",
		)
	}

	var logs bytes.Buffer
	serve := exec.Command(binary, "serve")
	serve.Env, serve.Stdout, serve.Stderr = a.env, &logs, &logs
	if err := serve.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		serve.Process.Kill()
		serve.Wait()
		if t.Failed() {
			t.Logf("server log:\n%s", logs.String())
		}
	})
	waitUntilUp(t, a.base)
	return a
}

// rows counts what the database holds for a patient and source, by table. Empty tables are left out.
func (a app) rows(t *testing.T, patientID uint, source string) map[string]int64 {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(a.database), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	counts := map[string]int64{}
	for _, table := range model.Owned {
		name := db.NamingStrategy.TableName(reflect.TypeOf(table).Elem().Name())
		var n int64
		if err := db.Table(name).Where("patient_id = ? AND source = ?", patientID, source).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			counts[name] = n
		}
	}
	return counts
}

// addUser creates a user through the binary's own command and returns its sign-in.
func (a app) addUser(t *testing.T, email, name, role string) account {
	acct := account{email: email, password: random(t)}
	a.manage(t, acct.password, "adduser", email, name, role)
	return acct
}

// manage runs one of the binary's user commands.
func (a app) manage(t *testing.T, password string, args ...string) {
	t.Helper()
	cmd := exec.Command(a.binary, args...)
	cmd.Env = append(a.env, "OVERLAY_PASSWORD="+password)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
}

func waitUntilUp(t *testing.T, base string) {
	for range 100 {
		if resp, err := http.Get(base + "/api/v1/me"); err == nil {
			resp.Body.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("server at %s did not start", base)
}

func freePort(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	return port
}

// random returns 32 random bytes, base64 encoded, for keys and passwords.
func random(t *testing.T) string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}
