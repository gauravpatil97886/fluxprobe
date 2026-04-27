package cost

import "fmt"

// money formats a dollar amount with thousands separators and no cents for
// values >= $100, two-decimal otherwise.
func money(v float64) string {
	if v >= 100 {
		return fmt.Sprintf("%s", commas(int64(v+0.5)))
	}
	return fmt.Sprintf("%.2f", v)
}

// Money is the exported variant used by the TUI.
func Money(v float64) string { return "$" + money(v) }

// MoneyPerMo formats v as "$X/mo".
func MoneyPerMo(v float64) string { return Money(v) + "/mo" }

func pct(v float64) string { return fmt.Sprintf("%.1f%%", v) }

func commas(n int64) string {
	neg := false
	if n < 0 {
		neg = true
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	out := ""
	for i, c := range []byte(s) {
		if i != 0 && (len(s)-i)%3 == 0 {
			out += ","
		}
		out += string(c)
	}
	if neg {
		return "-" + out
	}
	return out
}
