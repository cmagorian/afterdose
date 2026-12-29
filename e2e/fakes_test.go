package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Fake Dexcom and CareLink servers. Both serve the same synthetic day, so the
// test can check that readings and doses land on the same wall-clock times.

const dexcomLayout = "2006-01-02T15:04:05"

// dose is one row the fake CareLink export carries.
type dose struct {
	clock, kind, doseType string
	units, carbs          float64
	manual                bool
}

// oldDose sits a month before the synthetic day. Every export returns it, as a
// real source can return rows outside the requested span; the app must keep one copy.
var oldDose = dose{clock: "09:00:00", kind: "Rapid Acting", doseType: "THERAPY", units: 3}

const oldDoseDaysBefore = 30

var fakeDoses = []dose{
	{clock: "07:29:00", kind: "Rapid Acting", doseType: "PRIME", units: 2},
	{clock: "07:30:00", kind: "Rapid Acting", doseType: "THERAPY", units: 6, carbs: 45},
	{clock: "12:15:00", kind: "Rapid Acting", doseType: "THERAPY", units: 4, manual: true},
	{clock: "22:00:00", kind: "Long Acting", doseType: "THERAPY", units: 18},
}

// manualNote is the note on the hand-logged dose.
const manualNote = "AFR with lunch"

// providerText is what a refused refresh carries in its body. It must never reach a user.
const providerText = "PROVIDER-ONLY-TEXT"

// fakes is the running fake sources. Setting refuse makes every refresh fail.
// Setting hold makes each glucose request report on arrived, then wait for release.
type fakes struct {
	URL     string
	refuse  *atomic.Bool
	hold    *atomic.Bool
	arrived chan struct{}
	release chan struct{}
}

// holding wraps h with the pause that hold turns on.
func (f fakes) holding(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if f.hold.Load() {
			f.arrived <- struct{}{}
			<-f.release
		}
		h(w, r)
	}
}

// fakeProviders serves both sources under /dexcom and /carelink for one day.
func fakeProviders(t *testing.T, day time.Time) fakes {
	f := fakes{refuse: &atomic.Bool{}, hold: &atomic.Bool{}, arrived: make(chan struct{}, 100), release: make(chan struct{})}
	mux := http.NewServeMux()
	for _, name := range []string{"dexcom", "carelink"} {
		mux.HandleFunc("GET /"+name+"/login", signInPage)
		mux.HandleFunc("POST /"+name+"/token", tokenEndpoint(f.refuse))
	}
	mux.HandleFunc("GET /dexcom/v3/users/self/egvs", f.holding(egvs(day)))
	mux.HandleFunc("GET /carelink/profile", jsonReply(map[string]string{"username": "janedoe", "firstName": "Jane", "lastName": "Doe"}))
	mux.HandleFunc("GET /carelink/api/users/me", jsonReply(map[string]string{"username": "janedoe", "firstName": "Jane", "lastName": "Doe"}))
	mux.HandleFunc("POST /carelink/recent/display/message", recentDoses(day))
	mux.HandleFunc("GET /carelink/directory", directory)
	mux.HandleFunc("GET /carelink/sso.json", signInSettings)
	mux.HandleFunc("POST /carelink/reports/generateReport", generateReport)
	mux.HandleFunc("GET /carelink/reports/reportStatus", jsonReply(map[string]string{"status": "READY"}))
	storage := httptest.NewServer(export(day))
	t.Cleanup(storage.Close)
	mux.Handle("GET /carelink/reports/reportCsv", http.RedirectHandler(storage.URL+"/report.csv", http.StatusSeeOther))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	f.URL = server.URL
	return f
}

// signInPage approves at once and sends the browser back with a code.
func signInPage(w http.ResponseWriter, r *http.Request) {
	back, err := url.Parse(r.URL.Query().Get("redirect_uri"))
	if err != nil {
		http.Error(w, "bad redirect_uri", http.StatusBadRequest)
		return
	}
	back.RawQuery = url.Values{"code": {"fake-code"}, "state": {r.URL.Query().Get("state")}}.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound)
}

// directory lists one region for the US, the way CareLink's phone app finds its servers.
func directory(w http.ResponseWriter, r *http.Request) {
	root := "http://" + r.Host + "/carelink"
	jsonReply(map[string]any{
		"supportedCountries": []any{map[string]any{"DE": map[string]string{"region": "EU"}}, map[string]any{"US": map[string]string{"region": "US"}}},
		"CP": []any{
			map[string]any{"region": "EU"},
			map[string]any{"region": "US", "UseSSOConfiguration": "Auth0SSOConfiguration", "Auth0SSOConfiguration": root + "/sso.json", "baseUrlCareLink": root + "/api", "baseUrlCumulus": root + "/recent"},
		},
	})(w, r)
}

// signInSettings names the token endpoint.
func signInSettings(w http.ResponseWriter, r *http.Request) {
	host, port, _ := strings.Cut(r.Host, ":")
	number, _ := strconv.Atoi(port)
	jsonReply(map[string]any{
		"server":           map[string]any{"hostname": host, "port": number, "prefix": "carelink"},
		"system_endpoints": map[string]string{"token_endpoint_path": "/token"},
	})(w, r)
}

// tokenEndpoint answers the code exchange and every refresh with a fresh token
// pair. The access token expires at once, so each sync refreshes. A refresh
// fails the way a revoked grant does when refuse is set or the token was used before.
func tokenEndpoint(refuse *atomic.Bool) http.HandlerFunc {
	var used sync.Map
	return func(w http.ResponseWriter, r *http.Request) {
		refresh := r.FormValue("grant_type") == "refresh_token"
		spent := false
		if refresh {
			_, spent = used.LoadOrStore(r.FormValue("refresh_token"), true)
		}
		if refresh && (spent || refuse.Load()) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant", "error_description": providerText})
			return
		}
		jsonReply(map[string]any{
			"access_token":  "fake-access",
			"refresh_token": fmt.Sprintf("fake-refresh-%d", time.Now().UnixNano()),
			"token_type":    "Bearer",
			"expires_in":    1,
		})(w, r)
	}
}

// egvs returns a reading every 5 minutes across day, inside the requested range.
func egvs(day time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		from, _ := time.Parse(dexcomLayout, r.URL.Query().Get("startDate"))
		to, _ := time.Parse(dexcomLayout, r.URL.Query().Get("endDate"))
		records := []map[string]any{}
		for at := day; at.Before(day.Add(24 * time.Hour)); at = at.Add(5 * time.Minute) {
			if !at.Before(from) && at.Before(to) {
				records = append(records, map[string]any{
					"recordId":    at.Format(dexcomLayout),
					"displayTime": at.Format(dexcomLayout),
					"value":       100 + at.Hour()*5,
					"trend":       "flat",
				})
			}
		}
		jsonReply(map[string]any{"records": records})(w, r)
	}
}

// recentDoses is the phone app's view of the day. A note is stamped a few
// seconds off its dose, and one marker is not a dose.
func recentDoses(day time.Time) http.HandlerFunc {
	marker := func(clock, units, notes string) map[string]any {
		at := day.Format(time.DateOnly) + "T" + clock
		values := map[string]string{"insulinUnits": units, "notes": notes}
		return map[string]any{"type": "MANUAL_BOLUS", "timestamp": at, "displayTime": at, "data": map[string]any{"dataValues": values}}
	}
	return jsonReply(map[string]any{"patientData": map[string]any{"markers": []any{
		marker("07:30:00", "6.0", ""),
		marker("12:15:20", "4.0", manualNote),
		map[string]any{"type": "CALIBRATION", "displayTime": ""},
	}}})
}

// generateReport takes a request only with the headers the real service requires.
func generateReport(w http.ResponseWriter, r *http.Request) {
	for _, name := range []string{"ContentType", "Encoding", "Compression"} {
		if r.Header.Get(name) == "" {
			http.Error(w, "missing header "+name, http.StatusBadRequest)
			return
		}
	}
	jsonReply(map[string]string{"uuid": "report-1"})(w, r)
}

// export serves exportCSV the way file storage does. It refuses a request that
// carries the patient's token.
func export(day time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			http.Error(w, "token sent to file storage", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		w.Write(exportCSV(day))
	}
}

// exportCSV is a CareLink CSV in the real layout, with fakeDoses on day, oldDose
// a month earlier, one status row, and a Sensor section the parser must skip.
func exportCSV(day time.Time) []byte {
	date := day.Format("2006/01/02")
	old := day.AddDate(0, 0, -oldDoseDaysBefore).Format("2006/01/02")
	rows := []string{
		"Last Name,First Name,Patient ID,System ID,Start Date,End Date,Device,MiniMed Go",
		"Doe,Jane,P-1,S-1,,,MiniMed Go,",
		"-------,InPen/MDI,InPen,-------",
		"Index,Date,Time,InPen Dose Type,Dose Delivered Amount (U),Insulin Type,User Logged Delivered Amount,Dose Calculator Recommended Amount,Dose Calculator Carb Input (grams),Active Insulin Units",
		fmt.Sprintf("1,%s,06:00:00,,,,,,,1.5", date),
	}
	for i, d := range fakeDoses {
		rows = append(rows, doseRow(i+2, date, d))
	}
	rows = append(rows, doseRow(len(fakeDoses)+2, old, oldDose))
	rows = append(rows, "-------,Sensor,Sensor,-------", "Index,Date,Time,Sensor Glucose (mg/dL)", fmt.Sprintf("1,%s,07:30:00,999", date))
	return []byte(strings.Join(rows, "\n"))
}

// doseRow writes one dose in the export's column order. A manual dose fills the logged column, which carries a label.
func doseRow(index int, date string, d dose) string {
	amounts := map[bool][2]string{false: {num(d.units), ""}, true: {"", fmt.Sprintf("Insulin: %.2f", d.units)}}[d.manual]
	return fmt.Sprintf("%d,%s,%s,%s,%s,%s,%s,%s,%s,", index, date, d.clock, d.doseType, amounts[0], d.kind, amounts[1], num(d.units), num(d.carbs))
}

func num(f float64) string {
	return fmt.Sprintf("%g", f)
}

func jsonReply(body any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(body)
	}
}
