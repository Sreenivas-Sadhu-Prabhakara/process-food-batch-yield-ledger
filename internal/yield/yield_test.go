package yield

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
)

// garamMasala is the worked example in the README and on the Pages site.
func garamMasala(code, date string, outputGrams int64) Batch {
	return Batch{
		Code: code, Product: "Garam masala", Date: date,
		Inputs: []Input{
			{Material: "Coriander seed", Lot: "COR-2611-A", Grams: 10000, CostMinor: 180000},
			{Material: "Cumin", Lot: "CUM-0042", Grams: 4000, CostMinor: 140000},
			{Material: "Black pepper", Lot: "PEP-17", Grams: 2000, CostMinor: 130000},
			{Material: "Cardamom, clove, cinnamon", Lot: "WS-0907", Grams: 4000, CostMinor: 250000},
		},
		Losses: []Loss{
			{Stage: "Roasting moisture", Grams: 1200},
			{Stage: "Grinding dust", Grams: 400},
			{Stage: "Sieve rejects", Grams: 500, RecoveryMinor: 5000},
		},
		OutputGrams:   outputGrams,
		OverheadMinor: 90000,
	}
}

func TestParseDecimal(t *testing.T) {
	good := []struct {
		in     string
		places int
		want   int64
	}{
		{"12.5", 3, 12500}, {"0.250", 3, 250}, {" 1,23,456.75 ", 2, 12345675},
		{"7", 2, 700}, {".5", 2, 50}, {"5.", 2, 500}, {"", 2, 0}, {"0", 3, 0},
		{"+3.1", 1, 31}, {"000012.30", 2, 1230}, {"35", 0, 35},
	}
	for _, c := range good {
		got, err := ParseDecimal(c.in, c.places)
		if err != nil || got != c.want {
			t.Errorf("ParseDecimal(%q,%d) = %d, %v; want %d", c.in, c.places, got, err, c.want)
		}
	}
	for _, in := range []string{"-1", "1.234", "abc", ".", "1.2.3", "1e3", "12 kg", "9999999999999999"} {
		if _, err := ParseDecimal(in, 2); err == nil {
			t.Errorf("ParseDecimal(%q) should fail", in)
		}
	}
	if _, err := ParseDecimal("1.5", 0); err == nil || !strings.Contains(err.Error(), "whole") {
		t.Errorf("a fraction where a whole number is wanted should say so, got %v", err)
	}
}

func TestFormatDecimal(t *testing.T) {
	cases := map[string]string{
		FormatDecimal(44225, 2): "442.25", FormatDecimal(-150, 3): "-0.150",
		FormatDecimal(5, 2): "0.05", FormatDecimal(17750, 3): "17.750", FormatDecimal(42, 0): "42",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestMulDivRounding(t *testing.T) {
	if got := mulDiv(5, 1, 2); got != 3 {
		t.Errorf("half rounds up: got %d", got)
	}
	if got := mulDiv(-5, 1, 2); got != -3 {
		t.Errorf("negative half rounds away from zero: got %d", got)
	}
	if got := mulDiv(4, 1, 3); got != 1 {
		t.Errorf("below half rounds down: got %d", got)
	}
	if got := mulDivUp(4, 1, 3); got != 2 {
		t.Errorf("up rounds up: got %d", got)
	}
	if got := mulDivUp(6, 1, 3); got != 2 {
		t.Errorf("exact stays: got %d", got)
	}
	// would overflow int64 as a plain product
	if got := mulDiv(1_000_000_000_000, 10_000_000_000, 10_000_000_000); got != 1_000_000_000_000 {
		t.Errorf("big product: got %d", got)
	}
}

func TestWorkedExampleMetrics(t *testing.T) {
	m := garamMasala("GM-261201-01", "2026-12-01", 17750).Metrics(DefaultToleranceBP)
	want := Metrics{
		InputGrams: 20000, LossGrams: 2100, OutputGrams: 17750, UnaccountedGrams: 150,
		YieldBP: 8875, LossBP: 1050, UnaccountedBP: 75,
		MaterialMinor: 700000, OverheadMinor: 90000, RecoveryMinor: 5000, NetCostMinor: 785000,
		InputCostPerKg: 35000, CostPerKgMinor: 44225, Balanced: true,
	}
	if m != want {
		t.Fatalf("metrics\n got %+v\nwant %+v", m, want)
	}
}

func TestBalanceBoundaryIsExact(t *testing.T) {
	b := Batch{Inputs: []Input{{Material: "x", Grams: 10000}}, OutputGrams: 9900} // 100 g = exactly 1 %
	if !b.Metrics(100).Balanced {
		t.Error("exactly at tolerance should balance")
	}
	b.OutputGrams = 9899
	if b.Metrics(100).Balanced {
		t.Error("1 g past tolerance should not balance")
	}
	b.OutputGrams = 10101 // more came out than went in
	m := b.Metrics(100)
	if m.Balanced || m.UnaccountedGrams != -101 || m.UnaccountedBP != -101 {
		t.Errorf("gain should be negative and flagged: %+v", m)
	}
}

func TestScrappedBatchHasNoCostPerKg(t *testing.T) {
	b := Batch{Inputs: []Input{{Material: "besan", Grams: 5000, CostMinor: 50000}}, Losses: []Loss{{Stage: "burnt", Grams: 5000}}}
	m := b.Metrics(100)
	if m.CostPerKgMinor != 0 || m.YieldBP != 0 || !m.Balanced {
		t.Errorf("scrapped: %+v", m)
	}
}

func TestValidate(t *testing.T) {
	ok := garamMasala("GM-1", "2026-12-01", 17750)
	if err := ok.Clean().Validate(); err != nil {
		t.Fatalf("good batch refused: %v", err)
	}
	cases := map[string]func(b *Batch){
		"batch code":       func(b *Batch) { b.Code = "" },
		"may only use":     func(b *Batch) { b.Code = "GM 1" },
		"longer than":      func(b *Batch) { b.Code = strings.Repeat("A", 41) },
		"product name":     func(b *Batch) { b.Product = " " },
		"YYYY-MM-DD":       func(b *Batch) { b.Date = "01/12/2026" },
		"at least one":     func(b *Batch) { b.Inputs = nil },
		"name the mat":     func(b *Batch) { b.Inputs[0].Material = ""; b.Inputs[0].Lot = "x" },
		"more than zero":   func(b *Batch) { b.Inputs[1].Grams = 0 },
		"cost is out":      func(b *Batch) { b.Inputs[0].CostMinor = -1 },
		"name the stage":   func(b *Batch) { b.Losses[0].Stage = "" },
		"output weight":    func(b *Batch) { b.OutputGrams = -1 },
		"process cost":     func(b *Batch) { b.OverheadMinor = MaxMinor + 1 },
		"worth more":       func(b *Batch) { b.Losses[2].RecoveryMinor = 900000 },
		"recovered value":  func(b *Batch) { b.Losses[1].RecoveryMinor = -5 },
		"weight must be m": func(b *Batch) { b.Losses[1].Grams = MaxGrams + 1 },
	}
	for want, mutate := range cases {
		b := garamMasala("GM-1", "2026-12-01", 17750)
		mutate(&b)
		err := b.Clean().Validate()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
}

func TestCleanDropsBlankRowsAndNormalises(t *testing.T) {
	b := Batch{Code: " gm-1 ", Product: "  Garam   masala ", Inputs: []Input{{Material: "x", Grams: 1}, {}}, Losses: []Loss{{}}}
	c := b.Clean()
	if c.Code != "GM-1" || c.Product != "Garam masala" || len(c.Inputs) != 1 || len(c.Losses) != 0 {
		t.Errorf("clean: %+v", c)
	}
}

func TestPutReplaceRemoveAndProductSpelling(t *testing.T) {
	l := New()
	if _, err := l.Put(garamMasala("GM-2", "2026-12-02", 17600)); err != nil {
		t.Fatal(err)
	}
	b := garamMasala("gm-1", "2026-12-01", 17750)
	b.Product = "GARAM  MASALA"
	saved, err := l.Put(b)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Product != "Garam masala" || saved.Code != "GM-1" {
		t.Errorf("product spelling and code not normalised: %+v", saved)
	}
	if l.Batches[0].Code != "GM-1" {
		t.Error("batches should be in date order")
	}
	edited := garamMasala("GM-1", "2026-12-01", 17000)
	if _, err := l.Put(edited); err != nil {
		t.Fatal(err)
	}
	if len(l.Batches) != 2 {
		t.Fatalf("put with an existing code should replace, have %d", len(l.Batches))
	}
	if got, _ := l.Find("gm-1"); got.OutputGrams != 17000 {
		t.Error("replace did not take")
	}
	if _, err := l.Put(Batch{Code: "X"}); err == nil {
		t.Error("invalid batch accepted")
	}
	if len(l.Batches) != 2 {
		t.Error("a refused batch must leave the ledger alone")
	}
	if !l.Remove("gm-2") || l.Remove("GM-2") || len(l.Batches) != 1 {
		t.Error("remove")
	}
}

func TestProducts(t *testing.T) {
	l := New()
	mustPut(t, l, garamMasala("GM-1", "2026-12-01", 17750))
	mustPut(t, l, garamMasala("GM-2", "2026-12-03", 18000))
	mustPut(t, l, Batch{Code: "MB-1", Product: "Aloo bhujia", Date: "2026-12-02",
		Inputs: []Input{{Material: "Besan", Grams: 6000, CostMinor: 54000}, {Material: "Oil", Grams: 3000, CostMinor: 45000}},
		Losses: []Loss{{Stage: "Frying moisture", Grams: 1800}}, OutputGrams: 7100})
	l.Settings.Targets["garam masala"] = 8800
	ps := l.Products()
	if len(ps) != 2 || ps[0].Product != "Aloo bhujia" || ps[1].Product != "Garam masala" {
		t.Fatalf("products: %+v", ps)
	}
	gm := ps[1]
	// (17750+18000) / 40000 = 89.375 % → 8938 bp; cost (785000*2) / 35.75 kg = 43916.08 → 43916
	if gm.Batches != 2 || gm.YieldBP != 8938 || gm.CostPerKgMinor != 43916 || gm.LastDate != "2026-12-03" || gm.TargetBP != 8800 {
		t.Errorf("garam masala summary: %+v", gm)
	}
}

func TestConsistency(t *testing.T) {
	l := New()
	outputs := []int64{17750, 17800, 17700, 17760, 15000}
	for i, out := range outputs {
		mustPut(t, l, garamMasala("GM-"+string(rune('1'+i)), "2026-12-0"+string(rune('1'+i)), out))
	}
	l.Settings.Targets["Garam masala"] = 8700
	l.Settings.SigmaTenths = 15
	r, err := l.Consistency("garam MASALA")
	if err != nil {
		t.Fatal(err)
	}
	if r.Batches != 5 || r.MinYieldBP != 7500 || r.MaxYieldBP != 8900 {
		t.Fatalf("report: %+v", r)
	}
	last := r.Rows[4]
	if last.Z >= -1.5 {
		t.Errorf("the bad batch should be well below the mean, z=%v", last.Z)
	}
	joined := strings.Join(last.Flags, "|")
	for _, want := range []string{"below target", "σ below", "does not balance"} {
		if !strings.Contains(joined, want) {
			t.Errorf("flags %q missing %q", joined, want)
		}
	}
	if len(r.Rows[0].Flags) != 0 {
		t.Errorf("a normal batch should carry no flags: %v", r.Rows[0].Flags)
	}
	if r.Stages[0].Stage != "Roasting moisture" || r.Stages[0].Grams != 6000 || r.Stages[0].Batches != 5 || r.Stages[0].ShareBP != 600 {
		t.Errorf("stages: %+v", r.Stages)
	}
	if r.StdDevBP <= 0 || r.CVPercent <= 0 {
		t.Errorf("spread not computed: %+v", r)
	}
	if _, err := l.Consistency("Chakli"); err == nil {
		t.Error("unknown product should fail")
	}
}

func TestConsistencySkipsSigmaWithTwoBatches(t *testing.T) {
	l := New()
	mustPut(t, l, garamMasala("GM-1", "2026-12-01", 17750))
	mustPut(t, l, garamMasala("GM-2", "2026-12-02", 12000))
	r, _ := l.Consistency("Garam masala")
	for _, row := range r.Rows {
		if row.Z != 0 {
			t.Errorf("two batches cannot have a meaningful z: %+v", row)
		}
	}
}

func TestPriceWorkedExample(t *testing.T) {
	l := New()
	mustPut(t, l, garamMasala("GM-1", "2026-12-01", 17750))
	q, err := l.Price(PriceRequest{Product: "Garam masala", MarginBP: 3500, PackGrams: 100, CurrentPackMinor: 6000})
	if err != nil {
		t.Fatal(err)
	}
	// cost 442.25/kg → ÷ 0.65 = 680.3846 → 680.39 up
	// pack: 7850 × 0.1 / 17.75 = 44.225 → 44.23; ÷ 0.65 = 68.046 → 68.05
	// at 60.00: profit 15.77, margin 26.28 %
	if q.CostPerKgMinor != 44225 || q.PricePerKgMinor != 68039 || q.PackCostMinor != 4423 || q.PackPriceMinor != 6805 ||
		q.CurrentProfitPack != 1577 || q.CurrentMarginBP != 2628 {
		t.Errorf("quote: %+v", q)
	}
}

func TestPriceUsesLastNBatchesWeighted(t *testing.T) {
	l := New()
	mustPut(t, l, garamMasala("GM-1", "2026-12-01", 10000)) // a terrible batch, outside the window
	mustPut(t, l, garamMasala("GM-2", "2026-12-02", 17750))
	mustPut(t, l, garamMasala("GM-3", "2026-12-03", 17750))
	q, err := l.Price(PriceRequest{Product: "Garam masala", Last: 2})
	if err != nil {
		t.Fatal(err)
	}
	if q.BatchesUsed != 2 || q.FromDate != "2026-12-02" || q.CostPerKgMinor != 44225 || q.PricePerKgMinor != 44225 {
		t.Errorf("last-2 quote: %+v", q)
	}
	all, _ := l.Price(PriceRequest{Product: "Garam masala"})
	if all.BatchesUsed != 3 || all.WorstCostPerKg != 78500 || all.CostPerKgMinor <= 44225 {
		t.Errorf("all quote: %+v", all)
	}
	for _, bad := range []PriceRequest{
		{Product: "Garam masala", MarginBP: 10000}, {Product: "Garam masala", MarginBP: -1},
		{Product: "Garam masala", Last: -1}, {Product: "Garam masala", PackGrams: -1}, {Product: "Nope"},
	} {
		if _, err := l.Price(bad); err == nil {
			t.Errorf("should refuse %+v", bad)
		}
	}
}

func TestPriceRefusesWhenNothingCameOut(t *testing.T) {
	l := New()
	mustPut(t, l, Batch{Code: "X-1", Product: "Chakli", Date: "2026-12-01", Inputs: []Input{{Material: "Rice flour", Grams: 1000, CostMinor: 100}}})
	if _, err := l.Price(PriceRequest{Product: "Chakli"}); err == nil {
		t.Error("no output must not price")
	}
}

func TestTraceLot(t *testing.T) {
	l := New()
	mustPut(t, l, garamMasala("GM-1", "2026-12-01", 17750))
	b := garamMasala("GM-2", "2026-12-02", 17700)
	b.Inputs[0].Lot = "COR-2611-B"
	mustPut(t, l, b)
	mustPut(t, l, Batch{Code: "CP-1", Product: "Coriander powder", Date: "2026-12-03",
		Inputs:      []Input{{Material: "Coriander seed", Lot: "cor-2611-a", Grams: 5000, CostMinor: 90000}, {Material: "Coriander seed", Lot: "COR-2611-A ", Grams: 1000, CostMinor: 18000}},
		OutputGrams: 5600})
	tr, err := l.TraceLot("COR-2611-A")
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Hits) != 3 || tr.UsedGrams != 16000 || tr.OutputGrams != 17750+5600 {
		t.Errorf("trace: %+v", tr)
	}
	if _, err := l.TraceLot(" "); err == nil {
		t.Error("blank lot should fail")
	}
	lots := l.Lots()
	if len(lots) != 5 || lots[0] != "COR-2611-A" {
		t.Errorf("lots: %v", lots)
	}
}

func TestNextCode(t *testing.T) {
	l := New()
	got, err := l.NextCode("gm", "2026-12-01")
	if err != nil || got != "GM-261201-01" {
		t.Fatalf("first: %q %v", got, err)
	}
	mustPut(t, l, garamMasala("GM-261201-01", "2026-12-01", 17750))
	mustPut(t, l, garamMasala("GM-261201-07", "2026-12-01", 17750))
	mustPut(t, l, garamMasala("GM-261202-01", "2026-12-02", 17750))
	if got, _ := l.NextCode("GM", "2026-12-01"); got != "GM-261201-08" {
		t.Errorf("next: %q", got)
	}
	if got, _ := l.NextCode("", "2026-12-05"); got != "B-261205-01" {
		t.Errorf("default prefix: %q", got)
	}
	if _, err := l.NextCode("G M", "2026-12-01"); err == nil {
		t.Error("bad prefix")
	}
	if _, err := l.NextCode("GM", "1 Dec"); err == nil {
		t.Error("bad date")
	}
}

func TestSettingsValidate(t *testing.T) {
	s := New().Settings
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := []Settings{
		{Market: "US", ToleranceBP: 100, SigmaTenths: 20},
		{Market: India, ToleranceBP: -1, SigmaTenths: 20},
		{Market: India, ToleranceBP: 100, SigmaTenths: 2},
		{Market: India, ToleranceBP: 100, SigmaTenths: 20, Targets: map[string]int64{"x": 0}},
	}
	for _, b := range bad {
		if err := b.Validate(); err == nil {
			t.Errorf("should refuse %+v", b)
		}
	}
	if Philippines.Currency() != "PHP" || India.Currency() != "INR" {
		t.Error("currency")
	}
}

func TestWriteCSV(t *testing.T) {
	l := New()
	b := garamMasala("GM-1", "2026-12-01", 17750)
	b.Note = "=HYPERLINK(\"x\")"
	mustPut(t, l, b)
	over := garamMasala("GM-2", "2026-12-02", 18000)
	mustPut(t, l, over)
	var buf bytes.Buffer
	if err := WriteCSV(&buf, l); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || len(rows[1]) != len(CSVHeader) {
		t.Fatalf("rows: %d", len(rows))
	}
	r := rows[1]
	col := func(name string) string {
		for i, h := range CSVHeader {
			if h == name {
				return r[i]
			}
		}
		t.Fatalf("no column %s", name)
		return ""
	}
	if col("yield_pct") != "88.75" || col("cost_per_finished_kg") != "442.25" || col("input_kg") != "20.000" || col("currency") != "INR" {
		t.Errorf("row: %v", r)
	}
	if !strings.HasPrefix(col("note"), "'=") {
		t.Errorf("formula not neutralised: %q", col("note"))
	}
	if !strings.Contains(col("input_lots"), "Cumin: CUM-0042") {
		t.Errorf("lots: %q", col("input_lots"))
	}
	if rows[2][6] != "-0.100" {
		t.Errorf("a negative number must be written as a number: %q", rows[2][6])
	}
}

func mustPut(t *testing.T, l *Ledger, b Batch) {
	t.Helper()
	if _, err := l.Put(b); err != nil {
		t.Fatal(err)
	}
}
