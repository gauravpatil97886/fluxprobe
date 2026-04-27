package report

import (
	"fmt"

	"github.com/gauravpatil97886/fluxprobe/internal/engine"
)

// SLOCheck is one user-defined criterion and its outcome.
type SLOCheck struct {
	Name      string
	Threshold string
	Actual    string
	Passed    bool
}

// EvaluateSLO returns one entry per defined SLO criterion.
func EvaluateSLO(slo engine.SLO, r *engine.Result) []SLOCheck {
	out := []SLOCheck{}
	if slo.MaxP99Ms > 0 {
		p99 := float64(r.Histogram.ValueAtQuantile(99)) / 1000.0
		out = append(out, SLOCheck{
			Name:      "Max p99 latency",
			Threshold: fmt.Sprintf("≤ %.0fms", slo.MaxP99Ms),
			Actual:    fmt.Sprintf("%.0fms", p99),
			Passed:    p99 <= slo.MaxP99Ms,
		})
	}
	if slo.MaxErrorRate > 0 {
		errRate := 0.0
		if r.Total > 0 {
			errRate = float64(r.Failed) / float64(r.Total) * 100
		}
		out = append(out, SLOCheck{
			Name:      "Max error rate",
			Threshold: fmt.Sprintf("≤ %.2f%%", slo.MaxErrorRate),
			Actual:    fmt.Sprintf("%.2f%%", errRate),
			Passed:    errRate <= slo.MaxErrorRate,
		})
	}
	if slo.MinThroughput > 0 {
		dur := r.EndedAt.Sub(r.StartedAt).Seconds()
		rps := 0.0
		if dur > 0 {
			rps = float64(r.Total) / dur
		}
		out = append(out, SLOCheck{
			Name:      "Min throughput",
			Threshold: fmt.Sprintf("≥ %.0f req/s", slo.MinThroughput),
			Actual:    fmt.Sprintf("%.0f req/s", rps),
			Passed:    rps >= slo.MinThroughput,
		})
	}
	return out
}

// AllPassed returns true when every check passed (vacuously true when none).
func AllPassed(checks []SLOCheck) bool {
	for _, c := range checks {
		if !c.Passed {
			return false
		}
	}
	return true
}
