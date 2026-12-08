package yield

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Defaults for the owner's settings. Both are this tool's own conventions, not
// figures from any regulator, and both are editable.
const (
	DefaultToleranceBP int64 = 100 // a batch balancing within ±1 % of input weight
	DefaultSigmaTenths int64 = 20  // flag a batch whose yield is more than 2.0 σ from the product's mean
)

// Market decides the currency the figures are labelled in. It changes no
// arithmetic: paise and centavos are both hundredths.
type Market string

const (
	India       Market = "IN"
	Philippines Market = "PH"
)

// Currency is the ISO code shown beside money figures.
func (m Market) Currency() string {
	if m == Philippines {
		return "PHP"
	}
	return "INR"
}

// Settings are the owner's own thresholds.
type Settings struct {
	Market      Market `json:"market"`
	ToleranceBP int64  `json:"toleranceBP"`
	SigmaTenths int64  `json:"sigmaTenths"`
	// Targets is the yield a product is expected to make, in basis points,
	// keyed by product name as the owner typed it. A batch below its target is
	// flagged. A product with no target is judged only against its own spread.
	Targets map[string]int64 `json:"targets"`
}

// Validate refuses settings that would make every later answer nonsense.
func (s Settings) Validate() error {
	if s.Market != India && s.Market != Philippines {
		return fmt.Errorf("market %q is not IN or PH", s.Market)
	}
	if s.ToleranceBP < 0 || s.ToleranceBP > 5000 {
		return errors.New("the mass-balance tolerance must be between 0 % and 50 %")
	}
	if s.SigmaTenths < 5 || s.SigmaTenths > 60 {
		return errors.New("the spread threshold must be between 0.5 σ and 6.0 σ")
	}
	for name, bp := range s.Targets {
		if bp <= 0 || bp > 20000 {
			return fmt.Errorf("the target yield for %s must be more than 0 %% and at most 200 %%", name)
		}
	}
	return nil
}

// Ledger is the whole data file: settings and every batch.
type Ledger struct {
	Settings Settings `json:"settings"`
	Batches  []Batch  `json:"batches"`
}

// New is an empty ledger with default settings.
func New() *Ledger {
	l := &Ledger{}
	l.Normalise()
	return l
}

// Normalise fills defaults a hand-edited or older file may lack and puts the
// batches in date order, oldest first, then by code.
func (l *Ledger) Normalise() {
	if l.Settings.Market == "" {
		l.Settings.Market = India
	}
	if l.Settings.ToleranceBP == 0 {
		l.Settings.ToleranceBP = DefaultToleranceBP
	}
	if l.Settings.SigmaTenths == 0 {
		l.Settings.SigmaTenths = DefaultSigmaTenths
	}
	if l.Settings.Targets == nil {
		l.Settings.Targets = map[string]int64{}
	}
	if l.Batches == nil {
		l.Batches = []Batch{}
	}
	for i := range l.Batches {
		if l.Batches[i].Inputs == nil {
			l.Batches[i].Inputs = []Input{}
		}
		if l.Batches[i].Losses == nil {
			l.Batches[i].Losses = []Loss{}
		}
	}
	sort.SliceStable(l.Batches, func(i, j int) bool {
		if l.Batches[i].Date != l.Batches[j].Date {
			return l.Batches[i].Date < l.Batches[j].Date
		}
		return l.Batches[i].Code < l.Batches[j].Code
	})
}

// Put validates a batch and adds it, or replaces the batch with the same code.
// A product name that differs from an existing one only in case or spacing is
// rewritten to the existing spelling, so one product does not split in two.
func (l *Ledger) Put(b Batch) (Batch, error) {
	b = b.Clean()
	if err := b.Validate(); err != nil {
		return Batch{}, err
	}
	for _, existing := range l.Batches {
		if sameName(existing.Product, b.Product) {
			b.Product = existing.Product
			break
		}
	}
	for i := range l.Batches {
		if l.Batches[i].Code == b.Code {
			l.Batches[i] = b
			l.Normalise()
			return b, nil
		}
	}
	l.Batches = append(l.Batches, b)
	l.Normalise()
	return b, nil
}

// Remove deletes the batch with that code and reports whether there was one.
func (l *Ledger) Remove(code string) bool {
	code = strings.ToUpper(strings.TrimSpace(code))
	for i := range l.Batches {
		if l.Batches[i].Code == code {
			l.Batches = append(l.Batches[:i], l.Batches[i+1:]...)
			return true
		}
	}
	return false
}

// Find returns the batch with that code.
func (l *Ledger) Find(code string) (Batch, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	for _, b := range l.Batches {
		if b.Code == code {
			return b, true
		}
	}
	return Batch{}, false
}

// Target returns the owner's target yield for a product, if one is set.
func (l *Ledger) Target(product string) (int64, bool) {
	for name, bp := range l.Settings.Targets {
		if sameName(name, product) {
			return bp, true
		}
	}
	return 0, false
}

// productBatches returns the batches of one product, oldest first.
func (l *Ledger) productBatches(product string) []Batch {
	var out []Batch
	for _, b := range l.Batches {
		if sameName(b.Product, product) {
			out = append(out, b)
		}
	}
	return out
}

// ---------- products ----------

// ProductSummary is one line of the products table.
type ProductSummary struct {
	Product        string `json:"product"`
	Batches        int    `json:"batches"`
	InputGrams     int64  `json:"inputGrams"`
	OutputGrams    int64  `json:"outputGrams"`
	YieldBP        int64  `json:"yieldBP"`        // total output ÷ total input, so a big batch counts for more
	CostPerKgMinor int64  `json:"costPerKgMinor"` // total net cost ÷ total output
	LastDate       string `json:"lastDate"`
	TargetBP       int64  `json:"targetBP"` // 0 when none is set
}

// Products lists every product on the ledger with its weighted yield and cost.
func (l *Ledger) Products() []ProductSummary {
	var names []string
	for _, b := range l.Batches {
		seen := false
		for _, n := range names {
			if sameName(n, b.Product) {
				seen = true
				break
			}
		}
		if !seen {
			names = append(names, b.Product)
		}
	}
	sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
	out := make([]ProductSummary, 0, len(names))
	for _, name := range names {
		s := ProductSummary{Product: name}
		var cost int64
		for _, b := range l.productBatches(name) {
			m := b.Metrics(0)
			s.Batches++
			s.InputGrams += m.InputGrams
			s.OutputGrams += m.OutputGrams
			cost += m.NetCostMinor
			s.LastDate = b.Date
		}
		if s.InputGrams > 0 {
			s.YieldBP = mulDiv(s.OutputGrams, 10000, s.InputGrams)
		}
		if s.OutputGrams > 0 {
			s.CostPerKgMinor = mulDiv(cost, 1000, s.OutputGrams)
		}
		s.TargetBP, _ = l.Target(name)
		out = append(out, s)
	}
	return out
}

// ---------- consistency ----------

// ConsistencyRow is one batch as seen against the rest of its product.
type ConsistencyRow struct {
	Code           string   `json:"code"`
	Date           string   `json:"date"`
	InputGrams     int64    `json:"inputGrams"`
	OutputGrams    int64    `json:"outputGrams"`
	YieldBP        int64    `json:"yieldBP"`
	CostPerKgMinor int64    `json:"costPerKgMinor"`
	UnaccountedBP  int64    `json:"unaccountedBP"`
	Z              float64  `json:"z"` // (yield − mean) ÷ σ, rounded to two places; 0 when σ is 0 or fewer than three batches
	Flags          []string `json:"flags"`
}

// StageLoss totals one loss stage across a product's batches.
type StageLoss struct {
	Stage   string `json:"stage"`
	Grams   int64  `json:"grams"`
	ShareBP int64  `json:"shareBP"` // of total input weight
	Batches int    `json:"batches"` // how many batches recorded this stage
}

// Report is a product's batch-to-batch consistency.
type Report struct {
	Product          string           `json:"product"`
	Batches          int              `json:"batches"`
	Rows             []ConsistencyRow `json:"rows"`
	MeanYieldBP      float64          `json:"meanYieldBP"` // simple mean of batch yields
	StdDevBP         float64          `json:"stdDevBP"`    // sample standard deviation; 0 with fewer than two batches
	CVPercent        float64          `json:"cvPercent"`   // σ ÷ mean × 100
	MinYieldBP       int64            `json:"minYieldBP"`
	MaxYieldBP       int64            `json:"maxYieldBP"`
	WeightedYieldBP  int64            `json:"weightedYieldBP"`
	CostPerKgMinor   int64            `json:"costPerKgMinor"` // weighted
	MinCostPerKg     int64            `json:"minCostPerKg"`
	MaxCostPerKg     int64            `json:"maxCostPerKg"`
	TargetBP         int64            `json:"targetBP"`
	SigmaTenths      int64            `json:"sigmaTenths"`
	Stages           []StageLoss      `json:"stages"`
	UnaccountedGrams int64            `json:"unaccountedGrams"`
	UnaccountedBP    int64            `json:"unaccountedBP"`
}

// Consistency compares every batch of a product with the others: spread of
// yield, which batches fall outside it or below target, which do not balance,
// and where across all of them the weight goes.
func (l *Ledger) Consistency(product string) (Report, error) {
	batches := l.productBatches(product)
	if len(batches) == 0 {
		return Report{}, fmt.Errorf("no batches of %q are on the ledger", product)
	}
	r := Report{Product: batches[0].Product, Batches: len(batches), SigmaTenths: l.Settings.SigmaTenths, Rows: []ConsistencyRow{}, Stages: []StageLoss{}}
	r.TargetBP, _ = l.Target(product)

	var inG, outG, cost int64
	var sum float64
	stageIndex := map[string]int{}
	for i, b := range batches {
		m := b.Metrics(l.Settings.ToleranceBP)
		inG += m.InputGrams
		outG += m.OutputGrams
		cost += m.NetCostMinor
		r.UnaccountedGrams += m.UnaccountedGrams
		sum += float64(m.YieldBP)
		if i == 0 || m.YieldBP < r.MinYieldBP {
			r.MinYieldBP = m.YieldBP
		}
		if i == 0 || m.YieldBP > r.MaxYieldBP {
			r.MaxYieldBP = m.YieldBP
		}
		if m.OutputGrams > 0 && (r.MinCostPerKg == 0 || m.CostPerKgMinor < r.MinCostPerKg) {
			r.MinCostPerKg = m.CostPerKgMinor
		}
		if m.CostPerKgMinor > r.MaxCostPerKg {
			r.MaxCostPerKg = m.CostPerKgMinor
		}
		row := ConsistencyRow{Code: b.Code, Date: b.Date, InputGrams: m.InputGrams, OutputGrams: m.OutputGrams,
			YieldBP: m.YieldBP, CostPerKgMinor: m.CostPerKgMinor, UnaccountedBP: m.UnaccountedBP, Flags: []string{}}
		if m.OutputGrams == 0 {
			row.Flags = append(row.Flags, "no output — scrapped batch")
		}
		if !m.Balanced {
			row.Flags = append(row.Flags, fmt.Sprintf("does not balance: %s %% of input unaccounted for", FormatDecimal(m.UnaccountedBP, 2)))
		}
		if r.TargetBP > 0 && m.YieldBP < r.TargetBP {
			row.Flags = append(row.Flags, fmt.Sprintf("below target yield of %s %%", FormatDecimal(r.TargetBP, 2)))
		}
		r.Rows = append(r.Rows, row)

		seenHere := map[string]bool{}
		for _, loss := range b.Losses {
			key := strings.ToLower(collapse(loss.Stage))
			idx, ok := stageIndex[key]
			if !ok {
				idx = len(r.Stages)
				stageIndex[key] = idx
				r.Stages = append(r.Stages, StageLoss{Stage: loss.Stage})
			}
			r.Stages[idx].Grams += loss.Grams
			if !seenHere[key] {
				r.Stages[idx].Batches++
				seenHere[key] = true
			}
		}
	}

	n := float64(len(batches))
	r.MeanYieldBP = round2(sum / n)
	if len(batches) >= 2 {
		mean := sum / n
		var ss float64
		for _, row := range r.Rows {
			d := float64(row.YieldBP) - mean
			ss += d * d
		}
		sd := math.Sqrt(ss / (n - 1))
		r.StdDevBP = round2(sd)
		if mean > 0 {
			r.CVPercent = round2(sd / mean * 100)
		}
		// With two batches every z-score is ±0.71 whatever happened, so the
		// spread test only starts at three.
		if len(batches) >= 3 && sd > 0 {
			limit := float64(l.Settings.SigmaTenths) / 10
			for i := range r.Rows {
				z := (float64(r.Rows[i].YieldBP) - mean) / sd
				r.Rows[i].Z = round2(z)
				if math.Abs(z) > limit {
					dir := "below"
					if z > 0 {
						dir = "above"
					}
					r.Rows[i].Flags = append(r.Rows[i].Flags, fmt.Sprintf("yield %s σ %s the product mean", FormatDecimal(int64(math.Round(math.Abs(z)*100)), 2), dir))
				}
			}
		}
	}
	if inG > 0 {
		r.WeightedYieldBP = mulDiv(outG, 10000, inG)
		r.UnaccountedBP = mulDiv(r.UnaccountedGrams, 10000, inG)
		for i := range r.Stages {
			r.Stages[i].ShareBP = mulDiv(r.Stages[i].Grams, 10000, inG)
		}
	}
	if outG > 0 {
		r.CostPerKgMinor = mulDiv(cost, 1000, outG)
	}
	sort.SliceStable(r.Stages, func(i, j int) bool { return r.Stages[i].Grams > r.Stages[j].Grams })
	return r, nil
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// ---------- pricing ----------

// PriceRequest asks what a product should sell for.
type PriceRequest struct {
	Product   string
	Last      int   // the most recent N batches; 0 means all of them
	MarginBP  int64 // wanted margin on the selling price, not a markup
	PackGrams int64 // 0 to price per kilogram only
	// CurrentPackMinor is what a pack sells for today, to say what margin it
	// is really making. 0 to skip.
	CurrentPackMinor int64
}

// PriceQuote is the answer, every figure exclusive of GST or VAT.
type PriceQuote struct {
	Product           string `json:"product"`
	BatchesUsed       int    `json:"batchesUsed"`
	FromDate          string `json:"fromDate"`
	ToDate            string `json:"toDate"`
	OutputGrams       int64  `json:"outputGrams"`
	NetCostMinor      int64  `json:"netCostMinor"`
	CostPerKgMinor    int64  `json:"costPerKgMinor"`
	WorstCostPerKg    int64  `json:"worstCostPerKg"` // the dearest single batch in the window
	MarginBP          int64  `json:"marginBP"`
	PricePerKgMinor   int64  `json:"pricePerKgMinor"`
	PackGrams         int64  `json:"packGrams"`
	PackCostMinor     int64  `json:"packCostMinor"`
	PackPriceMinor    int64  `json:"packPriceMinor"`
	CurrentPackMinor  int64  `json:"currentPackMinor"`
	CurrentMarginBP   int64  `json:"currentMarginBP"` // signed; meaningful only when CurrentPackMinor > 0
	CurrentProfitPack int64  `json:"currentProfitPack"`
}

// Price turns real batch cost into a selling price. Cost per kg is the
// weighted cost of the chosen batches — total net cost over total finished
// weight — so one tiny trial batch cannot swing it. Prices round up, to the
// paisa or centavo, so the margin asked for is the margin got.
func (l *Ledger) Price(req PriceRequest) (PriceQuote, error) {
	if req.MarginBP < 0 || req.MarginBP >= 10000 {
		return PriceQuote{}, errors.New("the margin must be at least 0 % and less than 100 % of the selling price")
	}
	if req.Last < 0 {
		return PriceQuote{}, errors.New("the number of batches cannot be negative")
	}
	if req.PackGrams < 0 || req.PackGrams > 1_000_000 {
		return PriceQuote{}, errors.New("the pack size must be between 0 and 1,000 kg")
	}
	if req.CurrentPackMinor < 0 || req.CurrentPackMinor > MaxMinor {
		return PriceQuote{}, errors.New("the current pack price is out of range")
	}
	batches := l.productBatches(req.Product)
	if len(batches) == 0 {
		return PriceQuote{}, fmt.Errorf("no batches of %q are on the ledger", req.Product)
	}
	if req.Last > 0 && req.Last < len(batches) {
		batches = batches[len(batches)-req.Last:]
	}
	q := PriceQuote{Product: batches[0].Product, BatchesUsed: len(batches), MarginBP: req.MarginBP,
		PackGrams: req.PackGrams, CurrentPackMinor: req.CurrentPackMinor,
		FromDate: batches[0].Date, ToDate: batches[len(batches)-1].Date}
	for _, b := range batches {
		m := b.Metrics(0)
		q.OutputGrams += m.OutputGrams
		q.NetCostMinor += m.NetCostMinor
		if m.CostPerKgMinor > q.WorstCostPerKg {
			q.WorstCostPerKg = m.CostPerKgMinor
		}
	}
	if q.OutputGrams == 0 {
		return PriceQuote{}, fmt.Errorf("the chosen batches of %s produced nothing, so there is no cost per kg to price from", q.Product)
	}
	q.CostPerKgMinor = mulDiv(q.NetCostMinor, 1000, q.OutputGrams)
	q.PricePerKgMinor = mulDivUp(q.CostPerKgMinor, 10000, 10000-req.MarginBP)
	if req.PackGrams > 0 {
		// From the totals, not from the rounded per-kg figure, so a 50 g pack
		// does not inherit a rounding made at 1,000 g.
		q.PackCostMinor = mulDiv(q.NetCostMinor, req.PackGrams, q.OutputGrams)
		q.PackPriceMinor = mulDivUp(q.PackCostMinor, 10000, 10000-req.MarginBP)
		if req.CurrentPackMinor > 0 {
			q.CurrentProfitPack = req.CurrentPackMinor - q.PackCostMinor
			q.CurrentMarginBP = mulDiv(q.CurrentProfitPack, 10000, req.CurrentPackMinor)
		}
	}
	return q, nil
}

// ---------- traceability ----------

// TraceHit is one batch that used a given input lot.
type TraceHit struct {
	Code        string `json:"code"`
	Product     string `json:"product"`
	Date        string `json:"date"`
	Material    string `json:"material"`
	Grams       int64  `json:"grams"`
	OutputGrams int64  `json:"outputGrams"`
}

// Trace is a one-step-forward trace: every batch that used the lot.
type Trace struct {
	Lot         string     `json:"lot"`
	Hits        []TraceHit `json:"hits"`
	UsedGrams   int64      `json:"usedGrams"`
	OutputGrams int64      `json:"outputGrams"` // finished product that may carry the lot
}

// TraceLot finds every batch that drew on an input lot, matched ignoring case
// and spaces. A batch that used the lot on two lines appears once per line.
func (l *Ledger) TraceLot(lot string) (Trace, error) {
	lot = strings.TrimSpace(lot)
	if lot == "" {
		return Trace{}, errors.New("give the lot reference to trace")
	}
	t := Trace{Lot: lot, Hits: []TraceHit{}}
	for _, b := range l.Batches {
		counted := false
		for _, in := range b.Inputs {
			if in.Lot == "" || !sameName(in.Lot, lot) {
				continue
			}
			t.Hits = append(t.Hits, TraceHit{Code: b.Code, Product: b.Product, Date: b.Date, Material: in.Material, Grams: in.Grams, OutputGrams: b.OutputGrams})
			t.UsedGrams += in.Grams
			if !counted {
				t.OutputGrams += b.OutputGrams
				counted = true
			}
		}
	}
	return t, nil
}

// Lots lists every distinct input lot reference on the ledger, for the trace
// picker.
func (l *Ledger) Lots() []string {
	out := []string{}
	for _, b := range l.Batches {
		for _, in := range b.Inputs {
			if in.Lot == "" {
				continue
			}
			dup := false
			for _, seen := range out {
				if sameName(seen, in.Lot) {
					dup = true
					break
				}
			}
			if !dup {
				out = append(out, in.Lot)
			}
		}
	}
	sort.Strings(out)
	return out
}

// ---------- batch codes ----------

// NextCode proposes the next free code in the form PREFIX-YYMMDD-NN: the
// prefix the owner uses for the product or line, the production date, and a
// two-digit run number for that day. It is a suggestion; any code the owner
// already prints is accepted as it is.
func (l *Ledger) NextCode(prefix, date string) (string, error) {
	prefix = strings.ToUpper(strings.TrimSpace(prefix))
	if prefix == "" {
		prefix = "B"
	}
	for _, r := range prefix {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return "", fmt.Errorf("prefix %q may only use letters and digits", prefix)
		}
	}
	if len(prefix) > 12 {
		return "", errors.New("keep the prefix to 12 characters or fewer")
	}
	day, err := time.Parse(DateLayout, strings.TrimSpace(date))
	if err != nil {
		return "", fmt.Errorf("%q is not a date in the form YYYY-MM-DD", date)
	}
	stem := prefix + "-" + day.Format("060102") + "-"
	next := 1
	for _, b := range l.Batches {
		rest, ok := strings.CutPrefix(b.Code, stem)
		if !ok {
			continue
		}
		n, err := ParseDecimal(rest, 0)
		if err == nil && rest != "" && int(n) >= next {
			next = int(n) + 1
		}
	}
	return fmt.Sprintf("%s%02d", stem, next), nil
}
