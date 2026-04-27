package engine

import (
	"fmt"
	"time"
)

// Anomaly is a detected deviation from baseline during a test.
type Anomaly struct {
	At         time.Duration
	Kind       string // "latency_spike" | "error_spike"
	Message    string
	Before     float64
	After      float64
	Multiplier float64
}

// Detector tracks recent metrics and flags anomalies.
type Detector struct {
	startedAt time.Time

	// rolling 10s of p99 samples (one per second)
	p99Window []float64

	// rolling 5s of error rate samples
	errWindow []float64

	lastFlagP99   time.Time
	lastFlagError time.Time
}

func NewDetector(startedAt time.Time) *Detector {
	return &Detector{startedAt: startedAt}
}

// Sample feeds a new per-second snapshot. Returns an Anomaly if one is
// detected (caller forwards to dashboard); nil otherwise.
func (d *Detector) Sample(now time.Time, p99Ms, errRate float64) *Anomaly {
	d.p99Window = append(d.p99Window, p99Ms)
	if len(d.p99Window) > 10 {
		d.p99Window = d.p99Window[len(d.p99Window)-10:]
	}
	d.errWindow = append(d.errWindow, errRate)
	if len(d.errWindow) > 5 {
		d.errWindow = d.errWindow[len(d.errWindow)-5:]
	}

	if len(d.p99Window) >= 5 {
		avg := mean(d.p99Window[:len(d.p99Window)-1])
		if avg > 5 && p99Ms > 2*avg {
			if now.Sub(d.lastFlagP99) > 3*time.Second {
				d.lastFlagP99 = now
				return &Anomaly{
					At:         now.Sub(d.startedAt),
					Kind:       "latency_spike",
					Before:     avg,
					After:      p99Ms,
					Multiplier: p99Ms / avg,
					Message: fmt.Sprintf("p99 jumped from %.0fms to %.0fms (%.1fx)",
						avg, p99Ms, p99Ms/avg),
				}
			}
		}
	}

	if len(d.errWindow) >= 2 {
		first := d.errWindow[0]
		last := d.errWindow[len(d.errWindow)-1]
		if last-first > 5.0 {
			if now.Sub(d.lastFlagError) > 3*time.Second {
				d.lastFlagError = now
				return &Anomaly{
					At:      now.Sub(d.startedAt),
					Kind:    "error_spike",
					Before:  first,
					After:   last,
					Message: fmt.Sprintf("error rate climbed %.1f%% → %.1f%%", first, last),
				}
			}
		}
	}
	return nil
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}
