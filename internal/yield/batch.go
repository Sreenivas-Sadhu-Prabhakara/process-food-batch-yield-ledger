package yield

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Limits on a single figure. They exist to refuse a typing slip — a tonne
// typed where a kilogram was meant ten times over — not to cap a real unit.
const (
	MaxGrams      int64 = 1_000_000_000     // 1,000 tonnes in one line
	MaxMinor      int64 = 1_000_000_000_000 // 10,000,000,000.00 in one line
	MaxLines            = 200               // inputs or losses in one batch
	maxCodeLength       = 40
	DateLayout          = "2006-01-02"
)

// Input is one raw material, ingredient or packing-free consumable charged to
// a batch: chilli, coriander, oil, salt, besan. Lot is the supplier's lot or
// the owner's own goods-received reference for that material, and is what a
// trace-back follows. Cost is the whole cost of the quantity used, not a rate.
type Input struct {
	Material  string `json:"material"`
	Lot       string `json:"lot"`
	Grams     int64  `json:"grams"`
	CostMinor int64  `json:"costMinor"`
}

// Loss is weight that left the batch at a named stage and did not become
// finished product: moisture driven off in roasting or frying, dust from the
// grinder, coarse rejects from the sieve, spillage, QC samples. If the loss
// was sold or reused — sieve tailings sold as a lower grade, say — Recovery is
// what it fetched, and is credited against the batch's cost.
type Loss struct {
	Stage         string `json:"stage"`
	Grams         int64  `json:"grams"`
	RecoveryMinor int64  `json:"recoveryMinor"`
	Note          string `json:"note"`
}

// Batch is one production run, identified by the code printed on its packs.
type Batch struct {
	Code          string  `json:"code"`
	Product       string  `json:"product"`
	Date          string  `json:"date"`
	Inputs        []Input `json:"inputs"`
	Losses        []Loss  `json:"losses"`
	OutputGrams   int64   `json:"outputGrams"`
	OverheadMinor int64   `json:"overheadMinor"`
	Note          string  `json:"note"`
}

// Metrics is everything worked out from one batch. Percentages are basis
// points (1 bp = 0.01 %) so they stay integers.
type Metrics struct {
	InputGrams       int64 `json:"inputGrams"`
	LossGrams        int64 `json:"lossGrams"`
	OutputGrams      int64 `json:"outputGrams"`
	UnaccountedGrams int64 `json:"unaccountedGrams"` // input − losses − output; negative means more came out than went in
	YieldBP          int64 `json:"yieldBP"`          // output ÷ input
	LossBP           int64 `json:"lossBP"`           // recorded losses ÷ input
	UnaccountedBP    int64 `json:"unaccountedBP"`    // signed
	MaterialMinor    int64 `json:"materialMinor"`
	OverheadMinor    int64 `json:"overheadMinor"`
	RecoveryMinor    int64 `json:"recoveryMinor"`
	NetCostMinor     int64 `json:"netCostMinor"`   // material + overhead − recovery
	InputCostPerKg   int64 `json:"inputCostPerKg"` // material ÷ input kg: what the owner usually thinks a kilo costs
	CostPerKgMinor   int64 `json:"costPerKgMinor"` // net cost ÷ finished kg: what it really costs; 0 when nothing came out
	Balanced         bool  `json:"balanced"`       // |unaccounted| within the mass-balance tolerance
}

// Clean trims every text field and drops wholly empty lines, so a form posted
// with a blank trailing row does not fail validation.
func (b Batch) Clean() Batch {
	b.Code = strings.ToUpper(strings.TrimSpace(b.Code))
	b.Product = collapse(b.Product)
	b.Date = strings.TrimSpace(b.Date)
	b.Note = strings.TrimSpace(b.Note)
	inputs := make([]Input, 0, len(b.Inputs))
	for _, in := range b.Inputs {
		in.Material = collapse(in.Material)
		in.Lot = strings.TrimSpace(in.Lot)
		if in.Material == "" && in.Lot == "" && in.Grams == 0 && in.CostMinor == 0 {
			continue
		}
		inputs = append(inputs, in)
	}
	b.Inputs = inputs
	losses := make([]Loss, 0, len(b.Losses))
	for _, l := range b.Losses {
		l.Stage = collapse(l.Stage)
		l.Note = strings.TrimSpace(l.Note)
		if l.Stage == "" && l.Grams == 0 && l.RecoveryMinor == 0 && l.Note == "" {
			continue
		}
		losses = append(losses, l)
	}
	b.Losses = losses
	return b
}

// Validate refuses a batch that cannot be costed or traced. It does not
// refuse a batch whose mass balance is off — that is a finding to show, not an
// input error — nor one with no output, because a scrapped batch is exactly
// the kind of event the consistency view exists to surface.
func (b Batch) Validate() error {
	if b.Code == "" {
		return errors.New("a batch needs a batch code — the one printed on its packs")
	}
	if len(b.Code) > maxCodeLength {
		return fmt.Errorf("batch code %q is longer than %d characters", b.Code, maxCodeLength)
	}
	for _, r := range b.Code {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-/_.", r)) {
			return fmt.Errorf("batch code %q may only use letters, digits and - / _ .", b.Code)
		}
	}
	if b.Product == "" {
		return fmt.Errorf("batch %s needs a product name", b.Code)
	}
	if _, err := time.Parse(DateLayout, b.Date); err != nil {
		return fmt.Errorf("batch %s: %q is not a date in the form YYYY-MM-DD", b.Code, b.Date)
	}
	if len(b.Inputs) == 0 {
		return fmt.Errorf("batch %s needs at least one input", b.Code)
	}
	if len(b.Inputs) > MaxLines || len(b.Losses) > MaxLines {
		return fmt.Errorf("batch %s has more than %d lines", b.Code, MaxLines)
	}
	for i, in := range b.Inputs {
		if in.Material == "" {
			return fmt.Errorf("batch %s, input %d: name the material", b.Code, i+1)
		}
		if in.Grams <= 0 || in.Grams > MaxGrams {
			return fmt.Errorf("batch %s, input %d (%s): the weight must be more than zero and at most %s kg", b.Code, i+1, in.Material, FormatDecimal(MaxGrams, 3))
		}
		if in.CostMinor < 0 || in.CostMinor > MaxMinor {
			return fmt.Errorf("batch %s, input %d (%s): the cost is out of range", b.Code, i+1, in.Material)
		}
	}
	for i, l := range b.Losses {
		if l.Stage == "" {
			return fmt.Errorf("batch %s, loss %d: name the stage the weight was lost at", b.Code, i+1)
		}
		if l.Grams <= 0 || l.Grams > MaxGrams {
			return fmt.Errorf("batch %s, loss %d (%s): the weight must be more than zero and at most %s kg", b.Code, i+1, l.Stage, FormatDecimal(MaxGrams, 3))
		}
		if l.RecoveryMinor < 0 || l.RecoveryMinor > MaxMinor {
			return fmt.Errorf("batch %s, loss %d (%s): the recovered value is out of range", b.Code, i+1, l.Stage)
		}
	}
	if b.OutputGrams < 0 || b.OutputGrams > MaxGrams {
		return fmt.Errorf("batch %s: the output weight is out of range", b.Code)
	}
	if b.OverheadMinor < 0 || b.OverheadMinor > MaxMinor {
		return fmt.Errorf("batch %s: the process cost is out of range", b.Code)
	}
	m := b.Metrics(0)
	if m.RecoveryMinor > m.MaterialMinor+m.OverheadMinor {
		return fmt.Errorf("batch %s: what was recovered from losses is worth more than the whole batch cost", b.Code)
	}
	return nil
}

// Metrics works out yield, losses, mass balance and cost per finished kg.
// toleranceBP is how far, as a share of input weight, the unaccounted weight
// may drift either way before the batch is flagged as not balancing.
func (b Batch) Metrics(toleranceBP int64) Metrics {
	var m Metrics
	for _, in := range b.Inputs {
		m.InputGrams += in.Grams
		m.MaterialMinor += in.CostMinor
	}
	for _, l := range b.Losses {
		m.LossGrams += l.Grams
		m.RecoveryMinor += l.RecoveryMinor
	}
	m.OutputGrams = b.OutputGrams
	m.OverheadMinor = b.OverheadMinor
	m.UnaccountedGrams = m.InputGrams - m.LossGrams - m.OutputGrams
	m.NetCostMinor = m.MaterialMinor + m.OverheadMinor - m.RecoveryMinor
	if m.InputGrams > 0 {
		m.YieldBP = mulDiv(m.OutputGrams, 10000, m.InputGrams)
		m.LossBP = mulDiv(m.LossGrams, 10000, m.InputGrams)
		m.UnaccountedBP = mulDiv(m.UnaccountedGrams, 10000, m.InputGrams)
		m.InputCostPerKg = mulDiv(m.MaterialMinor, 1000, m.InputGrams)
		// Compare in grams, not rounded bp, so the boundary is exact.
		m.Balanced = abs(m.UnaccountedGrams)*10000 <= toleranceBP*m.InputGrams
	}
	if m.OutputGrams > 0 {
		m.CostPerKgMinor = mulDiv(m.NetCostMinor, 1000, m.OutputGrams)
	}
	return m
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// collapse trims and squeezes internal runs of whitespace, so "Garam  masala "
// and "Garam masala" are the same product.
func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// sameName compares product, stage or lot names the way a person means them:
// ignoring case and stray spaces.
func sameName(a, b string) bool { return strings.EqualFold(collapse(a), collapse(b)) }
