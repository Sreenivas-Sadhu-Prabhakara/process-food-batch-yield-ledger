package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"sort"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/process-food-batch-yield-ledger/internal/yield"
)

// maxBodyBytes caps every request body. A batch with two hundred lines is far
// inside this.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no outbound request of any
// kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/product", s.handleProduct)
	s.mux.HandleFunc("GET /api/price", s.handlePrice)
	s.mux.HandleFunc("GET /api/trace", s.handleTrace)
	s.mux.HandleFunc("GET /api/next-code", s.handleNextCode)
	s.mux.HandleFunc("GET /api/ledger.csv", s.handleExport)

	s.mux.HandleFunc("PUT /api/batch", s.handlePutBatch)
	s.mux.HandleFunc("DELETE /api/batch", s.handleDeleteBatch)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
}

// ---------- reads ----------

type batchView struct {
	yield.Batch
	Metrics yield.Metrics `json:"metrics"`
}

type targetView struct {
	Product string `json:"product"`
	YieldBP int64  `json:"yieldBP"`
}

type settingsView struct {
	Market      yield.Market `json:"market"`
	Currency    string       `json:"currency"`
	ToleranceBP int64        `json:"toleranceBP"`
	SigmaTenths int64        `json:"sigmaTenths"`
	Targets     []targetView `json:"targets"`
}

type stateResponse struct {
	DataFile string                 `json:"dataFile"`
	Settings settingsView           `json:"settings"`
	Batches  []batchView            `json:"batches"`
	Products []yield.ProductSummary `json:"products"`
	Lots     []string               `json:"lots"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{DataFile: s.store.Path(), Batches: []batchView{}}
	s.store.Read(func(l *yield.Ledger) {
		out.Settings = settingsView{Market: l.Settings.Market, Currency: l.Settings.Market.Currency(),
			ToleranceBP: l.Settings.ToleranceBP, SigmaTenths: l.Settings.SigmaTenths, Targets: []targetView{}}
		for name, bp := range l.Settings.Targets {
			out.Settings.Targets = append(out.Settings.Targets, targetView{Product: name, YieldBP: bp})
		}
		sort.Slice(out.Settings.Targets, func(i, j int) bool { return out.Settings.Targets[i].Product < out.Settings.Targets[j].Product })
		// newest first: the batch just made is the one the owner is looking for
		for i := len(l.Batches) - 1; i >= 0; i-- {
			b := l.Batches[i]
			out.Batches = append(out.Batches, batchView{Batch: b, Metrics: b.Metrics(l.Settings.ToleranceBP)})
		}
		out.Products = l.Products()
		out.Lots = l.Lots()
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleProduct(w http.ResponseWriter, r *http.Request) {
	var report yield.Report
	var err error
	s.store.Read(func(l *yield.Ledger) { report, err = l.Consistency(r.URL.Query().Get("name")) })
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handlePrice(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	req := yield.PriceRequest{Product: q.Get("product")}
	last, err := yield.ParseDecimal(q.Get("last"), 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("number of batches: %w", err))
		return
	}
	req.Last = int(last)
	fields := []struct {
		name, label string
		places      int
		into        *int64
	}{
		{"margin", "margin", 2, &req.MarginBP},
		{"packG", "pack size", 0, &req.PackGrams},
		{"current", "current pack price", 2, &req.CurrentPackMinor},
	}
	for _, f := range fields {
		if *f.into, err = yield.ParseDecimal(q.Get(f.name), f.places); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("%s: %w", f.label, err))
			return
		}
	}
	var quote yield.PriceQuote
	s.store.Read(func(l *yield.Ledger) { quote, err = l.Price(req) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, quote)
}

func (s *Server) handleTrace(w http.ResponseWriter, r *http.Request) {
	var trace yield.Trace
	var err error
	s.store.Read(func(l *yield.Ledger) { trace, err = l.TraceLot(r.URL.Query().Get("lot")) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, trace)
}

func (s *Server) handleNextCode(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var code string
	var err error
	s.store.Read(func(l *yield.Ledger) { code, err = l.NextCode(q.Get("prefix"), q.Get("date")) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"code": code})
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="batch-ledger.csv"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop; an export touches nothing on disk.
	s.store.Read(func(l *yield.Ledger) { _ = yield.WriteCSV(w, l) })
}

// ---------- writes ----------

// batchIn is a batch as the form sends it: every weight in kilograms and
// every amount in rupees or pesos, as the decimal text the owner typed. The
// server converts them exactly to grams and minor units, so the interface
// never does arithmetic on money.
type batchIn struct {
	Code    string `json:"code"`
	Product string `json:"product"`
	Date    string `json:"date"`
	Note    string `json:"note"`
	Inputs  []struct {
		Material string `json:"material"`
		Lot      string `json:"lot"`
		Kg       string `json:"kg"`
		Cost     string `json:"cost"`
	} `json:"inputs"`
	Losses []struct {
		Stage     string `json:"stage"`
		Kg        string `json:"kg"`
		Recovered string `json:"recovered"`
		Note      string `json:"note"`
	} `json:"losses"`
	OutputKg    string `json:"outputKg"`
	ProcessCost string `json:"processCost"`
}

func (in batchIn) toBatch() (yield.Batch, error) {
	b := yield.Batch{Code: in.Code, Product: in.Product, Date: in.Date, Note: in.Note}
	var err error
	if b.OutputGrams, err = yield.ParseDecimal(in.OutputKg, 3); err != nil {
		return b, fmt.Errorf("output weight: %w", err)
	}
	if b.OverheadMinor, err = yield.ParseDecimal(in.ProcessCost, 2); err != nil {
		return b, fmt.Errorf("process cost: %w", err)
	}
	for i, line := range in.Inputs {
		g, err := yield.ParseDecimal(line.Kg, 3)
		if err != nil {
			return b, fmt.Errorf("input %d weight: %w", i+1, err)
		}
		c, err := yield.ParseDecimal(line.Cost, 2)
		if err != nil {
			return b, fmt.Errorf("input %d cost: %w", i+1, err)
		}
		b.Inputs = append(b.Inputs, yield.Input{Material: line.Material, Lot: line.Lot, Grams: g, CostMinor: c})
	}
	for i, line := range in.Losses {
		g, err := yield.ParseDecimal(line.Kg, 3)
		if err != nil {
			return b, fmt.Errorf("loss %d weight: %w", i+1, err)
		}
		v, err := yield.ParseDecimal(line.Recovered, 2)
		if err != nil {
			return b, fmt.Errorf("loss %d recovered value: %w", i+1, err)
		}
		b.Losses = append(b.Losses, yield.Loss{Stage: line.Stage, Grams: g, RecoveryMinor: v, Note: line.Note})
	}
	return b, nil
}

func (s *Server) handlePutBatch(w http.ResponseWriter, r *http.Request) {
	var in batchIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	batch, err := in.toBatch()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved yield.Batch
	if err := s.store.Write(func(l *yield.Ledger) error {
		var err error
		saved, err = l.Put(batch)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteBatch(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	if err := s.store.Write(func(l *yield.Ledger) error {
		if !l.Remove(code) {
			return fmt.Errorf("no batch %q is on the ledger", code)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": strings.ToUpper(strings.TrimSpace(code))})
}

type settingsIn struct {
	Market       yield.Market `json:"market"`
	TolerancePct string       `json:"tolerancePct"`
	Sigma        string       `json:"sigma"`
	Targets      []struct {
		Product  string `json:"product"`
		YieldPct string `json:"yieldPct"`
	} `json:"targets"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	next := yield.Settings{Market: in.Market, Targets: map[string]int64{}}
	var err error
	if next.ToleranceBP, err = yield.ParseDecimal(in.TolerancePct, 2); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("mass-balance tolerance: %w", err))
		return
	}
	if next.SigmaTenths, err = yield.ParseDecimal(in.Sigma, 1); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("spread threshold: %w", err))
		return
	}
	for _, t := range in.Targets {
		name := strings.Join(strings.Fields(t.Product), " ")
		if name == "" && strings.TrimSpace(t.YieldPct) == "" {
			continue
		}
		if name == "" {
			writeError(w, http.StatusBadRequest, errors.New("a target yield needs a product name"))
			return
		}
		bp, err := yield.ParseDecimal(t.YieldPct, 2)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("target yield for %s: %w", name, err))
			return
		}
		next.Targets[name] = bp
	}
	if err := next.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(l *yield.Ledger) error {
		l.Settings = next
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
