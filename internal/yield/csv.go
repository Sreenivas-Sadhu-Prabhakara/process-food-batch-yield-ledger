package yield

import (
	"encoding/csv"
	"io"
	"strconv"
	"strings"
)

// CSVHeader is the first row of the ledger export.
var CSVHeader = []string{
	"batch_code", "date", "product",
	"input_kg", "recorded_loss_kg", "output_kg", "unaccounted_kg",
	"yield_pct", "recorded_loss_pct", "unaccounted_pct", "balances",
	"currency", "material_cost", "process_cost", "recovered", "net_cost",
	"input_cost_per_kg", "cost_per_finished_kg",
	"losses_by_stage", "input_lots", "note",
}

// WriteCSV writes one row per batch, with every worked figure, for a
// spreadsheet or an auditor. Weights are kilograms to three places, money to
// two, percentages to two.
func WriteCSV(w io.Writer, l *Ledger) error {
	out := csv.NewWriter(w)
	if err := out.Write(CSVHeader); err != nil {
		return err
	}
	currency := l.Settings.Market.Currency()
	for _, b := range l.Batches {
		m := b.Metrics(l.Settings.ToleranceBP)
		var stages, lots []string
		for _, loss := range b.Losses {
			stages = append(stages, loss.Stage+" "+FormatDecimal(loss.Grams, 3))
		}
		for _, in := range b.Inputs {
			if in.Lot != "" {
				lots = append(lots, in.Material+": "+in.Lot)
			}
		}
		row := []string{
			b.Code, b.Date, b.Product,
			FormatDecimal(m.InputGrams, 3), FormatDecimal(m.LossGrams, 3), FormatDecimal(m.OutputGrams, 3), FormatDecimal(m.UnaccountedGrams, 3),
			FormatDecimal(m.YieldBP, 2), FormatDecimal(m.LossBP, 2), FormatDecimal(m.UnaccountedBP, 2), strconv.FormatBool(m.Balanced),
			currency, FormatDecimal(m.MaterialMinor, 2), FormatDecimal(m.OverheadMinor, 2), FormatDecimal(m.RecoveryMinor, 2), FormatDecimal(m.NetCostMinor, 2),
			FormatDecimal(m.InputCostPerKg, 2), FormatDecimal(m.CostPerKgMinor, 2),
			strings.Join(stages, "; "), strings.Join(lots, "; "), b.Note,
		}
		for i := range row {
			row[i] = safeCell(row[i])
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// safeCell stops a spreadsheet treating typed text as a formula. Numbers this
// file writes itself (a negative unaccounted weight) are left alone.
func safeCell(s string) string {
	if s == "" || !strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return s
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return s
	}
	return "'" + s
}
