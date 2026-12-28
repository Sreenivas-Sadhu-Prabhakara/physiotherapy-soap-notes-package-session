package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/physiotherapy-soap-notes-package-session/internal/physio"
)

var fixed = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "clinic-data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	return NewServer(store, ui, func() time.Time { return fixed }), path
}

func call(t *testing.T, s *Server, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func mustOK(t *testing.T, s *Server, method, path, body string) map[string]any {
	t.Helper()
	code, out := call(t, s, method, path, body)
	if code != http.StatusOK {
		t.Fatalf("%s %s: %d %v", method, path, code, out)
	}
	return out
}

func seed(t *testing.T, s *Server) {
	mustOK(t, s, "POST", "/api/entry", `{"entry":{"kind":"therapist","therapist":{"name":"Asha Rao","slotsPerWeek":30,"from":"2026-12-01"}}}`)
	mustOK(t, s, "POST", "/api/entry", `{"entry":{"kind":"patient","patient":{"name":"Ravi Kumar","phone":"+91 98450 12345"}}}`)
}

func TestPriceTravelsAsTextIntoMinorUnits(t *testing.T) {
	s, _ := newTestServer(t)
	seed(t, s)
	out := mustOK(t, s, "POST", "/api/entry", `{"entry":{"kind":"package","package":{"patientId":2,"name":"10 sessions","sessions":10,"startsOn":"2026-12-01"}},"price":"12,000.50"}`)
	pkg := out["entry"].(map[string]any)["package"].(map[string]any)
	if pkg["priceMinor"].(float64) != 1200050 || pkg["currency"] != "INR" {
		t.Fatalf("%v", pkg)
	}
	if code, _ := call(t, s, "POST", "/api/entry", `{"entry":{"kind":"package","package":{"patientId":2,"name":"x","sessions":10,"startsOn":"2026-12-01"}},"price":"100.505"}`); code != 400 {
		t.Fatal("a third decimal must be refused, not rounded")
	}
	if code, _ := call(t, s, "POST", "/api/entry", `{"entry":{"kind":"package","package":{"patientId":2,"name":"x","sessions":10,"startsOn":"2026-12-01","priceMinor":5}}}`); code != 400 {
		t.Fatal("a package with no price text must be refused")
	}
}

func TestVisitAnswerCarriesTheWallet(t *testing.T) {
	s, _ := newTestServer(t)
	seed(t, s)
	mustOK(t, s, "POST", "/api/entry", `{"entry":{"kind":"package","package":{"patientId":2,"name":"Pack","sessions":1,"startsOn":"2026-12-01"}},"price":"500"}`)
	out := mustOK(t, s, "POST", "/api/entry", `{"entry":{"kind":"visit","visit":{"patientId":2,"therapistId":1,"date":"2026-12-20","payAs":"package"}}}`)
	if out["wallet"].(map[string]any)["usable"].(float64) != 0 {
		t.Fatalf("%v", out["wallet"])
	}
	// back-dated visit takes the session and the answer names the visit that lost it
	out = mustOK(t, s, "POST", "/api/entry", `{"entry":{"kind":"visit","visit":{"patientId":2,"therapistId":1,"date":"2026-12-10","payAs":"package"}}}`)
	ch := out["changes"].([]any)
	if len(ch) != 1 || ch[0].(map[string]any)["to"] != "not covered by any package" || ch[0].(map[string]any)["patient"] != "Ravi Kumar" {
		t.Fatalf("%v", ch)
	}
	if code, out := call(t, s, "POST", "/api/entry", `{"entry":{"kind":"visit","visit":{"patientId":2,"therapistId":1,"date":"2026-12-29","payAs":"package"}}}`); code != 400 || !strings.Contains(out["error"].(string), "after today") {
		t.Fatalf("a visit tomorrow must be refused: %v", out)
	}
}

func TestPreviewSavesNothing(t *testing.T) {
	s, path := newTestServer(t)
	seed(t, s)
	mustOK(t, s, "POST", "/api/entry", `{"entry":{"kind":"package","package":{"patientId":2,"name":"Pack","sessions":5,"startsOn":"2026-12-01"}},"price":"500"}`)
	mustOK(t, s, "POST", "/api/entry", `{"entry":{"kind":"visit","visit":{"patientId":2,"therapistId":1,"date":"2026-12-10","payAs":"package"}}}`)
	before, _ := os.ReadFile(path)
	out := mustOK(t, s, "POST", "/api/preview", `{"entry":{"kind":"void","void":{"target":3,"reason":"typed the wrong number of sessions"}}}`)
	if out["saved"] != false || len(out["changes"].([]any)) != 1 {
		t.Fatalf("%v", out)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("a preview wrote to the data file")
	}
	state := mustOK(t, s, "GET", "/api/state", "")
	if state["entries"].(float64) != 4 {
		t.Fatal("a preview changed the log in memory")
	}
}

func TestBackupNameCarriesNoIdentifier(t *testing.T) {
	s, _ := newTestServer(t)
	seed(t, s)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", "/api/backup.json", nil))
	cd := rec.Header().Get("Content-Disposition")
	if cd != `attachment; filename="physio-clinic-backup-2026-12-28.json"` || !strings.Contains(rec.Body.String(), "Ravi Kumar") {
		t.Fatalf("%q", cd)
	}
}

func TestUnknownFieldsAndBadIDsRefused(t *testing.T) {
	s, _ := newTestServer(t)
	if code, _ := call(t, s, "POST", "/api/entry", `{"entry":{"kind":"patient","patient":{"name":"A","remaining":10}}}`); code != 400 {
		t.Fatal("an unknown field must be refused, not ignored")
	}
	if code, _ := call(t, s, "GET", "/api/patient?id=abc", ""); code != 400 {
		t.Fatal("bad id")
	}
	if code, _ := call(t, s, "GET", "/api/patient?id=42", ""); code != 404 {
		t.Fatal("missing patient")
	}
	if code, _ := call(t, s, "PUT", "/api/settings", `{"clinic":"x","currency":"USD","lowSessions":2,"expiryWarnDays":14}`); code != 400 {
		t.Fatal("unknown currency")
	}
}

func TestInterfaceIsServed(t *testing.T) {
	s, _ := newTestServer(t)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Content-Security-Policy") {
		t.Fatalf("index: %d", rec.Code)
	}
}

func TestStoreSurvivesRestartAndRefusesDamage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "d.json")
	st, _ := OpenStore(path)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("opening must not create the file")
	}
	if _, _, err := st.Append(physio.Entry{Kind: physio.KindPatient, Patient: &physio.Patient{Name: "Ravi"}}, fixed); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("the record must be readable by its owner only, got %v", info.Mode().Perm())
	}
	again, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	again.Read(func(l *physio.Log) {
		if len(l.Entries) != 1 {
			t.Fatal("entry lost across restart")
		}
	})
	raw, _ := os.ReadFile(path)
	for name, content := range map[string]string{
		"empty":      "",
		"cut off":    string(raw[:len(raw)/2]),
		"not ours":   `{"format":"something-else","settings":{"currency":"INR"},"entries":[]}`,
		"renumbered": strings.Replace(string(raw), `"id": 1`, `"id": 7`, 1),
		// The tool always writes "entries": [], so a file without the list has lost the record.
		"null entries": `{"format":"physio-log-v1","settings":{"currency":"INR","lowSessions":2,"expiryWarnDays":14},"entries":null}`,
		"no entries":   `{"format":"physio-log-v1","settings":{"currency":"INR","lowSessions":2,"expiryWarnDays":14}}`,
	} {
		bad := filepath.Join(dir, strings.ReplaceAll(name, " ", "-")+".json")
		_ = os.WriteFile(bad, []byte(content), 0o600)
		if _, err := OpenStore(bad); err == nil {
			t.Errorf("%s file must be refused", name)
		}
	}
}

func TestFailedSaveLeavesMemoryUnchanged(t *testing.T) {
	dir := t.TempDir()
	st, _ := OpenStore(filepath.Join(dir, "sub", "d.json"))
	_ = os.WriteFile(filepath.Join(dir, "sub"), []byte("a file where the folder should be"), 0o600)
	if _, _, err := st.Append(physio.Entry{Kind: physio.KindPatient, Patient: &physio.Patient{Name: "Ravi"}}, fixed); err == nil {
		t.Fatal("the save should fail")
	}
	st.Read(func(l *physio.Log) {
		if len(l.Entries) != 0 {
			t.Fatal("memory changed although the file was not saved")
		}
	})
}

// A page open in another tab can send a plain cross-site form post to the
// loopback address. It must not be able to void a visit: a void cannot be undone.
func TestCrossSiteWriteRefused(t *testing.T) {
	s, _ := newTestServer(t)
	seed(t, s)
	mustOK(t, s, "POST", "/api/entry", `{"entry":{"kind":"visit","visit":{"patientId":2,"therapistId":1,"date":"2026-12-20","payAs":"no-charge","note":{}}}}`)
	for _, method := range []string{"POST", "PUT"} {
		path := map[string]string{"POST": "/api/entry", "PUT": "/api/settings"}[method]
		body := map[string]string{"POST": `{"entry":{"kind":"void","void":{"target":3,"reason":"drive-by"}}}`, "PUT": `{"clinic":"x","currency":"PHP","lowSessions":0,"expiryWarnDays":0}`}[method]
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Origin", "http://evil.example")
		req.Header.Set("Content-Type", "text/plain")
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("a cross-site %s got %d: %s", method, rec.Code, rec.Body.String())
		}
	}
	s.store.Read(func(l *physio.Log) {
		if len(l.Entries) != 3 || l.Settings.Currency != "INR" {
			t.Fatalf("a cross-site write changed the record: %d entries, currency %s", len(l.Entries), l.Settings.Currency)
		}
	})
	// The tool's own page still writes: same origin as the address it is served on.
	req := httptest.NewRequest("POST", "/api/entry", strings.NewReader(`{"entry":{"kind":"void","void":{"target":3,"reason":"typed in error"}}}`))
	req.Header.Set("Origin", "http://"+req.Host)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("a same-origin write got %d: %s", rec.Code, rec.Body.String())
	}
}
