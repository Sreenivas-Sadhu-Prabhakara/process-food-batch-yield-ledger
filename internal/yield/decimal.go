// Package yield is the arithmetic of a process-food batch: what went in, what
// was lost at each stage, what came out, what it all cost, and how one batch
// compares with the last ten of the same product.
//
// Weights are whole grams and money is whole minor units (paise or centavos),
// both int64. Nothing here touches a binary float on its way to a money figure:
// decimals typed by a person are parsed exactly, and every division rounds once,
// half away from zero, through big.Int so no intermediate product can overflow.
// The only floats are the spread statistics (standard deviation, z-score),
// which are about grams-per-hundred, never about money.
package yield

import (
	"fmt"
	"math/big"
	"strings"
)

// ParseDecimal reads a plain decimal typed by a person — "12.5", "1,23,456.75",
// " 0.250 " — into an integer scaled by 10^places, exactly. It refuses
// negatives, more decimal places than places, and anything that is not a
// number. Thousands separators (commas, in either the Indian or the Western
// grouping) are ignored. An empty string is zero.
func ParseDecimal(s string, places int) (int64, error) {
	raw := strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if raw == "" {
		return 0, nil
	}
	if strings.HasPrefix(raw, "-") {
		return 0, fmt.Errorf("%q must not be negative", s)
	}
	raw = strings.TrimPrefix(raw, "+")
	whole, frac, _ := strings.Cut(raw, ".")
	if whole == "" && frac == "" {
		return 0, fmt.Errorf("%q is not a number", s)
	}
	if len(frac) > places {
		if places == 0 {
			return 0, fmt.Errorf("%q must be a whole number", s)
		}
		return 0, fmt.Errorf("%q has more than %d decimal places", s, places)
	}
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%q is not a number", s)
		}
	}
	digits := strings.TrimLeft(whole+frac+strings.Repeat("0", places-len(frac)), "0")
	if len(digits) > 15 {
		return 0, fmt.Errorf("%q is too large", s)
	}
	var v int64
	for _, r := range digits {
		v = v*10 + int64(r-'0')
	}
	return v, nil
}

// FormatDecimal writes a scaled integer back out with exactly places decimals:
// FormatDecimal(44225, 2) is "442.25", FormatDecimal(-150, 3) is "-0.150".
func FormatDecimal(v int64, places int) string {
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	if places == 0 {
		return fmt.Sprintf("%s%d", sign, v)
	}
	scale := int64(1)
	for range places {
		scale *= 10
	}
	return fmt.Sprintf("%s%d.%0*d", sign, v/scale, places, v%scale)
}

// mulDiv returns a*b/c rounded half away from zero, computed in big.Int so the
// product cannot overflow. c must not be zero.
func mulDiv(a, b, c int64) int64 {
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	d := big.NewInt(c)
	q, r := new(big.Int).QuoRem(n, d, new(big.Int))
	// |r|*2 >= |d| → round away from zero.
	r2 := new(big.Int).Abs(r)
	r2.Lsh(r2, 1)
	if r2.Cmp(new(big.Int).Abs(d)) >= 0 {
		if n.Sign()*d.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	return q.Int64()
}

// mulDivUp returns a*b/c rounded up, for non-negative operands. A selling
// price is rounded up so the margin asked for is never quietly missed by a
// fraction of a paisa.
func mulDivUp(a, b, c int64) int64 {
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	d := big.NewInt(c)
	q, r := new(big.Int).QuoRem(n, d, new(big.Int))
	if r.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	return q.Int64()
}
