package main

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/process-food-batch-yield-ledger/internal/yield"
)

func newTestServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "ledger.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	return NewServer(store, ui), store
}

func do(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(method, target, reader))
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

// The worked example as the form would send it: kilograms and rupees as text.
func exampleForm(code, outputKg string) map[string]any {
	return map[string]any{
		"code": code, "product": "Garam masala", "date": "2026-12-01", "note": "",
		"inputs": []map[string]string{
			{"material": "Coriander seed", "lot": "COR-2611-A", "kg": "10", "cost": "1,800"},
			{"material": "Cumin", "lot": "CUM-0042", "kg": "4.000", "cost": "1400"},
			{"material": "Black pepper", "lot": "PEP-17", "kg": "2", "cost": "1300.00"},
			{"material": "Cardamom, clove, cinnamon", "lot": "WS-0907", "kg": "4", "cost": "2500"},
			{"material": "", "lot": "", "kg": "", "cost": ""}, // blank trailing row
		},
		"losses": []map[string]string{
			{"stage": "Roasting moisture", "kg": "1.2", "recovered": "", "note": ""},
			{"stage": "Grinding dust", "kg": "0.4", "recovered": "", "note": ""},
			{"stage": "Sieve rejects", "kg": "0.5", "recovered": "50", "note": "sold as grade B"},
		},
		"outputKg": outputKg, "processCost": "900",
	}
}

func TestServesTheInterfaceWithHeaders(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := do(t, srv, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<!DOCTYPE html>") {
		t.Fatalf("GET / = %d %q", rec.Code, rec.Body.String())
	}
	for _, h := range []string{"X-Content-Type-Options", "Referrer-Policy", "Cache-Control"} {
		if rec.Header().Get(h) == "" {
			t.Errorf("%s not set", h)
		}
	}
}

func TestBatchRoundTripThroughTheAPI(t *testing.T) {
	srv, store := newTestServer(t)

	rec := do(t, srv, http.MethodPut, "/api/batch", exampleForm("gm-261201-01", "17.75"))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/batch = %d %s", rec.Code, rec.Body)
	}
	saved := decode[yield.Batch](t, rec)
	if saved.Code != "GM-261201-01" || len(saved.Inputs) != 4 || saved.Inputs[0].CostMinor != 180000 || saved.OutputGrams != 17750 {
		t.Fatalf("saved: %+v", saved)
	}

	state := decode[stateResponse](t, do(t, srv, http.MethodGet, "/api/state", nil))
	if len(state.Batches) != 1 || state.Batches[0].Metrics.CostPerKgMinor != 44225 || state.Batches[0].Metrics.YieldBP != 8875 {
		t.Fatalf("state: %+v", state.Batches)
	}
	if state.Settings.Currency != "INR" || len(state.Products) != 1 || len(state.Lots) != 4 {
		t.Errorf("state: %+v", state)
	}

	// It is on disk, with owner-only permissions.
	info, err := os.Stat(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v", info.Mode().Perm())
	}
	reopened, err := OpenStore(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(l *yield.Ledger) {
		if len(l.Batches) != 1 || l.Batches[0].Losses[2].RecoveryMinor != 5000 {
			t.Errorf("reloaded: %+v", l.Batches)
		}
	})

	report := decode[yield.Report](t, do(t, srv, http.MethodGet, "/api/product?name=garam+masala", nil))
	if report.Batches != 1 || report.Stages[0].Stage != "Roasting moisture" {
		t.Errorf("report: %+v", report)
	}

	quote := decode[yield.PriceQuote](t, do(t, srv, http.MethodGet, "/api/price?product=Garam+masala&margin=35&packG=100&current=60", nil))
	if quote.PackPriceMinor != 6805 || quote.CurrentMarginBP != 2628 {
		t.Errorf("quote: %+v", quote)
	}

	trace := decode[yield.Trace](t, do(t, srv, http.MethodGet, "/api/trace?lot=cum-0042", nil))
	if len(trace.Hits) != 1 || trace.Hits[0].Code != "GM-261201-01" {
		t.Errorf("trace: %+v", trace)
	}

	next := decode[map[string]string](t, do(t, srv, http.MethodGet, "/api/next-code?prefix=GM&date=2026-12-01", nil))
	if next["code"] != "GM-261201-02" {
		t.Errorf("next code: %v", next)
	}

	csvRec := do(t, srv, http.MethodGet, "/api/ledger.csv", nil)
	if !strings.HasPrefix(csvRec.Header().Get("Content-Type"), "text/csv") || !strings.Contains(csvRec.Body.String(), "GM-261201-01,2026-12-01,Garam masala,20.000") {
		t.Errorf("csv: %s", csvRec.Body)
	}

	if rec := do(t, srv, http.MethodDelete, "/api/batch?code=gm-261201-01", nil); rec.Code != http.StatusOK {
		t.Errorf("delete = %d", rec.Code)
	}
	if rec := do(t, srv, http.MethodDelete, "/api/batch?code=gm-261201-01", nil); rec.Code != http.StatusNotFound {
		t.Errorf("second delete = %d", rec.Code)
	}
}

func TestBadInputIsRefusedAndNothingIsWritten(t *testing.T) {
	srv, store := newTestServer(t)
	cases := []struct {
		body any
		want string
	}{
		{exampleForm("GM-1", "17.7505"), "decimal places"},
		{exampleForm("GM 1", "17.75"), "may only use"},
		{map[string]any{"code": "X", "surprise": true}, "could not read"},
	}
	bad := exampleForm("GM-1", "17.75")
	bad["inputs"].([]map[string]string)[1]["cost"] = "-5"
	cases = append(cases, struct {
		body any
		want string
	}{bad, "negative"})
	for _, c := range cases {
		rec := do(t, srv, http.MethodPut, "/api/batch", c.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("want 400 %q, got %d %s", c.want, rec.Code, rec.Body)
		}
	}
	if _, err := os.Stat(store.Path()); !os.IsNotExist(err) {
		t.Error("a refused batch must not create the data file")
	}
	for _, target := range []string{"/api/price?product=x&margin=abc", "/api/price?product=nope", "/api/trace?lot=", "/api/next-code?date=x"} {
		if rec := do(t, srv, http.MethodGet, target, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d", target, rec.Code)
		}
	}
	if rec := do(t, srv, http.MethodGet, "/api/product?name=nope", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown product = %d", rec.Code)
	}
}

func TestSettings(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := do(t, srv, http.MethodPut, "/api/settings", map[string]any{
		"market": "PH", "tolerancePct": "1.5", "sigma": "2.5",
		"targets": []map[string]string{{"product": " Chicharon ", "yieldPct": "62.5"}, {"product": "", "yieldPct": ""}},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("settings = %d %s", rec.Code, rec.Body)
	}
	state := decode[stateResponse](t, rec)
	s := state.Settings
	if s.Currency != "PHP" || s.ToleranceBP != 150 || s.SigmaTenths != 25 || len(s.Targets) != 1 || s.Targets[0].Product != "Chicharon" || s.Targets[0].YieldBP != 6250 {
		t.Errorf("settings: %+v", s)
	}
	for _, body := range []map[string]any{
		{"market": "US", "tolerancePct": "1", "sigma": "2"},
		{"market": "IN", "tolerancePct": "1", "sigma": "0.1"},
		{"market": "IN", "tolerancePct": "x", "sigma": "2"},
		{"market": "IN", "tolerancePct": "1", "sigma": "2", "targets": []map[string]string{{"product": "", "yieldPct": "50"}}},
	} {
		if rec := do(t, srv, http.MethodPut, "/api/settings", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%v accepted: %d", body, rec.Code)
		}
	}
	// a refused change leaves the saved settings alone
	if got := decode[stateResponse](t, do(t, srv, http.MethodGet, "/api/state", nil)).Settings.Market; got != yield.Philippines {
		t.Errorf("market changed to %s", got)
	}
}

func TestStoreRefusesRubbishAndStartsEmpty(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(filepath.Join(dir, "missing", "ledger.json"))
	if err != nil {
		t.Fatal(err)
	}
	store.Read(func(l *yield.Ledger) {
		if len(l.Batches) != 0 || l.Settings.ToleranceBP != yield.DefaultToleranceBP {
			t.Errorf("empty ledger: %+v", l)
		}
	})
	rubbish := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(rubbish, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(rubbish); err == nil {
		t.Error("rubbish accepted")
	}
	// a save leaves no temporary file behind
	if err := store.Write(func(l *yield.Ledger) error { return nil }); err != nil {
		t.Fatal(err)
	}
	entries, _ := fs.Glob(os.DirFS(filepath.Join(dir, "missing")), "*")
	if len(entries) != 1 || entries[0] != "ledger.json" {
		t.Errorf("files after save: %v", entries)
	}
}
