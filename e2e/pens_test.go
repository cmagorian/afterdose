package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"afterdose/internal/model"
)

// nightscoutFile is a treatments list the way xDrip+ writes one. The first two
// doses came from pens, the third is a meal, and extra adds more records.
func nightscoutFile(day time.Time, extra ...map[string]any) []byte {
	date := day.Format(time.DateOnly)
	records := []map[string]any{
		{"created_at": date + "T16:00:00.000Z", "sysTime": date + "T08:00:00.000-0800", "utcOffset": 0, "insulin": 5, "carbs": 0,
			"notes": "PEN TEST0001\nNovoPen 6", "insulinInjections": `[{"insulin":"NovoRapid","units":5.0}]`, "enteredBy": "xDrip NFC scan"},
		{"created_at": date + "T17:30:00.000Z", "utcOffset": -480, "insulin": 2, "insulinInjections": "[]", "notes": nil},
		{"created_at": date + "T18:00:00.000Z", "utcOffset": 0, "carbs": 30},
	}
	body, _ := json.Marshal(append(records, extra...))
	return body
}

// tidepoolFile is a Tidepool export. Its first dose is the Nightscout file's
// first dose too, stamped a minute later.
func tidepoolFile(day time.Time) []byte {
	date := day.Format(time.DateOnly)
	body, _ := json.Marshal([]map[string]any{
		{"type": "bolus", "subType": "normal", "normal": 5, "time": date + "T16:01:00.000Z", "timezoneOffset": -480},
		{"type": "insulin", "deviceTime": date + "T21:00:00", "time": date + "T05:00:00.000Z", "dose": map[string]any{"total": 18, "units": "Units"},
			"formulation": map[string]any{"simple": map[string]any{"actingType": "long", "brand": "Tresiba"}}, "notes": []string{"bedtime"}},
		{"type": "cbg", "value": 7.1, "units": "mmol/L", "time": date + "T16:00:00.000Z"},
		{"type": "upload", "notes": "a different shape", "time": date + "T16:00:00.000Z"},
	})
	return body
}

// logFile is a pen log with a byte order mark and a blank row, as Excel saves one.
func logFile(rows ...string) []byte {
	file := "\uFEFFtime,Units,Insulin,Carbs,Note\n,,,,\n"
	for _, row := range rows {
		file += row + "\n"
	}
	return []byte(file)
}

// checkPens uploads one file of each kind for a patient with no other data.
func checkPens(t *testing.T, app app, day time.Time) {
	home := signIn(t, app.base, app.addUser(t, "pens@example.test", "Jane Doe", "patient"))
	path := fmt.Sprintf("/patients/%d", home.user.ID)
	date := day.Format(time.DateOnly)
	upload := func(t *testing.T, source string, file []byte, want int) {
		t.Helper()
		call[json.RawMessage](t, home, http.MethodPost, path+"/uploads/"+source, file, want)
	}
	doses := func(t *testing.T, want ...model.Dose) {
		t.Helper()
		got := call[model.Overlay](t, home, http.MethodGet, path+dayQuery(day), nil, http.StatusOK).Doses
		if len(got) != len(want) {
			t.Fatalf("want %d doses, got %d: %+v", len(want), len(got), got)
		}
		for i := range want {
			want[i].Time = day.Add(want[i].Time.Sub(time.Time{}))
			if got[i] != want[i] {
				t.Errorf("dose %d:\n got %+v\nwant %+v", i, got[i], want[i])
			}
		}
	}
	at := func(hour, minute int) time.Time {
		return time.Time{}.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
	}
	from := func(source string) model.Owner { return model.Owner{Source: source} }

	novo := model.Dose{Owner: from("nightscout"), Time: at(8, 0), Units: 5, Kind: model.RapidActing,
		Note: "PEN TEST0001\nNovoPen 6", Insulin: "NovoRapid", InsulinFrom: model.FromSource}
	unnamed := model.Dose{Owner: from("nightscout"), Time: at(9, 30), Units: 2}
	long := model.Dose{Owner: from("tidepool"), Time: at(21, 0), Units: 18, Kind: model.LongActing,
		Note: "bedtime", Insulin: "Tresiba", InsulinFrom: model.FromSource}
	typed := model.Dose{Owner: from("penlog"), Time: at(12, 15), Units: 4.5, Kind: model.RapidActing, Manual: true, CarbsG: 40,
		Note: "lunch", Insulin: "Lyumjev", InsulinFrom: model.FromSource}

	t.Run("a Nightscout file fills the chart once, in the patient's own time", func(t *testing.T) {
		for range 2 {
			upload(t, "nightscout", nightscoutFile(day), http.StatusOK)
		}
		doses(t, novo, unnamed)
	})

	t.Run("a dose with no local time is refused", func(t *testing.T) {
		upload(t, "nightscout", nightscoutFile(day, map[string]any{"created_at": date + "T20:00:00.000Z", "utcOffset": 0, "insulin": 3}), http.StatusBadRequest)
		doses(t, novo, unnamed)
	})

	t.Run("a dose that two services carry counts once", func(t *testing.T) {
		upload(t, "tidepool", tidepoolFile(day), http.StatusOK)
		doses(t, novo, unnamed, long)
	})

	t.Run("a pen log covers any other pen", func(t *testing.T) {
		upload(t, "penlog", logFile(date+" 12:15,4.5,Lyumjev,40,lunch"), http.StatusOK)
		doses(t, novo, unnamed, typed, long)
	})

	t.Run("a pen log refuses unclear dates and impossible amounts", func(t *testing.T) {
		for _, row := range []string{"03/04/2026 12:15,4,,,", date + " 13:00,NaN,,,", date + " 13:00,900,,,", date + " 13:00,0,,,", date + " 13:00,-2,,,"} {
			upload(t, "penlog", logFile(row), http.StatusBadRequest)
		}
	})

	t.Run("a source that takes files by hand gives no agent key", func(t *testing.T) {
		call[map[string]string](t, home, http.MethodPost, path+"/agents/tidepool", nil, http.StatusBadRequest)
	})

	t.Run("unlinking one service leaves the other's copy of a shared dose", func(t *testing.T) {
		call[map[string]string](t, home, http.MethodDelete, path+"/links/nightscout", nil, http.StatusNoContent)
		shared := model.Dose{Owner: from("tidepool"), Time: at(8, 1), Units: 5}
		doses(t, shared, typed, long)
	})
}
