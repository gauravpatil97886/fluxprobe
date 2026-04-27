package report

import (
	"fmt"
	"sort"
	"strings"

	"github.com/gauravpatil97886/fluxprobe/internal/engine"
)

// Summary is the rule-based plain-English narrative built from a Result.
type Summary struct {
	Headline        string
	Verdict         string // "PASSED" / "FAILED" / "PARTIAL"
	Paragraphs      []string
	Recommendations []string
	SLOChecks       []SLOCheck
}

// Generate builds a Summary from a completed Result.
func Generate(r *engine.Result) Summary {
	checks := EvaluateSLO(r.Config.SLO, r)
	verdict := "PASSED"
	if len(checks) > 0 && !AllPassed(checks) {
		verdict = "FAILED"
	}

	dur := r.EndedAt.Sub(r.StartedAt).Seconds()
	rps := 0.0
	if dur > 0 {
		rps = float64(r.Total) / dur
	}
	errRate := 0.0
	if r.Total > 0 {
		errRate = float64(r.Failed) / float64(r.Total) * 100
	}
	p50 := float64(r.Histogram.ValueAtQuantile(50)) / 1000.0
	p95 := float64(r.Histogram.ValueAtQuantile(95)) / 1000.0
	p99 := float64(r.Histogram.ValueAtQuantile(99)) / 1000.0
	p999 := float64(r.Histogram.ValueAtQuantile(99.9)) / 1000.0

	paragraphs := []string{}

	// Overall health.
	switch {
	case verdict == "PASSED" && errRate < 0.1:
		paragraphs = append(paragraphs, fmt.Sprintf(
			"Your endpoint handled the load well. Across %d requests at an average of %.0f req/s, error rate stayed at %.2f%% and p99 settled at %.0fms.",
			r.Total, rps, errRate, p99))
	case verdict == "PASSED":
		paragraphs = append(paragraphs, fmt.Sprintf(
			"The test passed all SLOs, but a non-trivial %.2f%% of requests errored — worth a closer look before declaring victory.",
			errRate))
	default:
		paragraphs = append(paragraphs, fmt.Sprintf(
			"The test failed at least one SLO. p99 reached %.0fms over %d requests, with a %.2f%% error rate.",
			p99, r.Total, errRate))
	}

	// Latency story.
	switch {
	case p99 > 4*p95 && p95 > 0:
		paragraphs = append(paragraphs,
			fmt.Sprintf("p99 (%.0fms) diverges sharply from p95 (%.0fms). A small fraction of requests is dragging the tail — typical causes are GC pauses, lock contention, or an occasional cold cache.",
				p99, p95))
	case p99 > 2*p50 && p50 > 0:
		paragraphs = append(paragraphs,
			fmt.Sprintf("Latency distribution is reasonable: p50 %.0fms, p95 %.0fms, p99 %.0fms. The tail is bounded.", p50, p95, p99))
	}
	if p999 > 3*p99 && p99 > 0 {
		paragraphs = append(paragraphs,
			fmt.Sprintf("p99.9 reached %.0fms — outliers are an order of magnitude worse than typical. If your real users care about worst-case behavior, this is where to look first.",
				p999))
	}

	// Mode-aware sweep narrative.
	if r.Config.Mode == engine.ModeSweep && r.PeakConc > 0 {
		paragraphs = append(paragraphs, fmt.Sprintf(
			"Stress sweep peaked at %d concurrent workers before the test stopped — that is the practical capacity ceiling under your SLO and error budget.",
			r.PeakConc))
	}

	// Anomalies.
	if n := len(r.Anomalies); n > 0 {
		largest := r.Anomalies[0]
		for _, a := range r.Anomalies {
			if a.Multiplier > largest.Multiplier {
				largest = a
			}
		}
		paragraphs = append(paragraphs, fmt.Sprintf(
			"%d anomalies were detected during the test. The most significant occurred at t=%.0fs: %s.",
			n, largest.At.Seconds(), largest.Message))
	} else {
		paragraphs = append(paragraphs, "No anomalies were flagged — performance was steady across the run.")
	}

	// Errors.
	if r.Failed > 0 {
		topCode, topCount := topStatus(r.StatusCounts)
		topErr, topErrCount := topErr(r.Errors)
		switch {
		case topCode >= 500:
			paragraphs = append(paragraphs, fmt.Sprintf(
				"The dominant failure was HTTP %d (%d occurrences). %s",
				topCode, topCount, explainHTTP(topCode)))
		case topErrCount > 0:
			paragraphs = append(paragraphs, fmt.Sprintf(
				"The most common failure mode was \"%s\" (%d times). %s",
				topErr, topErrCount, explainErr(topErr)))
		}
	}

	// Connection timing.
	dnsP := float64(0)
	tlsP := float64(0)
	if h := r.TimingHist["dns"]; h != nil {
		dnsP = float64(h.Mean()) / 1000.0
	}
	if h := r.TimingHist["tls"]; h != nil {
		tlsP = float64(h.Mean()) / 1000.0
	}
	if dnsP > 0 || tlsP > 0 {
		switch {
		case tlsP > 100:
			paragraphs = append(paragraphs, fmt.Sprintf(
				"TLS handshake averaged %.0fms — that is high. Look at session resumption, HTTP/2 (so the handshake is amortized), or moving the TLS terminator closer to clients.",
				tlsP))
		case dnsP+tlsP > 50:
			paragraphs = append(paragraphs, fmt.Sprintf(
				"DNS averaged %.0fms and TLS averaged %.0fms. Connection setup is a meaningful share of latency — keep-alive (default) is doing real work for you here.",
				dnsP, tlsP))
		default:
			paragraphs = append(paragraphs, fmt.Sprintf(
				"DNS resolution averaged %.0fms and TLS handshake averaged %.0fms — connection overhead is not your bottleneck.",
				dnsP, tlsP))
		}
	}

	// SLO verdict line.
	if len(checks) > 0 {
		if verdict == "PASSED" {
			paragraphs = append(paragraphs, "Every SLO held. Ship it (or push harder next time).")
		} else {
			fails := []string{}
			for _, c := range checks {
				if !c.Passed {
					fails = append(fails, fmt.Sprintf("%s (got %s, threshold %s)", c.Name, c.Actual, c.Threshold))
				}
			}
			paragraphs = append(paragraphs, "SLO BREACHED: "+strings.Join(fails, "; ")+".")
		}
	}

	// Recommendations.
	recs := []string{}
	if tlsP > 100 {
		recs = append(recs, "Enable TLS session resumption or move to HTTP/2 to amortize handshake cost across requests.")
	}
	if p99 > 4*p95 && p95 > 0 {
		recs = append(recs, "Investigate p99 outliers: profile for GC pauses, lock contention, or slow downstream calls. Tail latency rarely improves accidentally.")
	}
	if errRate > 1.0 {
		recs = append(recs, "Error rate exceeds 1% — capture full request/response bodies for the failing class and reproduce in isolation before scaling.")
	}
	if dnsP+tlsP > 60 && r.Config.ConnMode == engine.ConnFresh {
		recs = append(recs, "Fresh connection mode adds significant overhead. Use keep-alive (default) unless you are explicitly testing cold-start behavior.")
	}
	if len(r.Anomalies) > 0 {
		recs = append(recs, "Cross-reference anomaly timestamps with upstream service logs and dashboards — coincident error and latency spikes usually point at a single trigger.")
	}
	if r.Config.Mode == engine.ModeSoak && len(r.P99Series) > 30 {
		first := mean(r.P99Series[:len(r.P99Series)/3])
		last := mean(r.P99Series[2*len(r.P99Series)/3:])
		if last > first*1.3 && first > 0 {
			recs = append(recs, fmt.Sprintf("Soak test shows degradation over time: p99 climbed from %.0fms early to %.0fms late. Check for memory leaks, connection-pool exhaustion, or growing data structures.", first, last))
		}
	}
	if len(recs) == 0 {
		recs = append(recs, "No specific recommendations — the run looks healthy across the metrics inspected.")
	}

	headline := fmt.Sprintf("%s — %.0f req/s, p99 %.0fms, %.2f%% errors over %.0fs",
		r.Config.Name, rps, p99, errRate, dur)

	return Summary{
		Headline:        headline,
		Verdict:         verdict,
		Paragraphs:      paragraphs,
		Recommendations: recs,
		SLOChecks:       checks,
	}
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

func topStatus(m map[int]int) (int, int) {
	type kv struct {
		k, v int
	}
	xs := []kv{}
	for k, v := range m {
		if k >= 500 {
			xs = append(xs, kv{k, v})
		}
	}
	sort.Slice(xs, func(i, j int) bool { return xs[i].v > xs[j].v })
	if len(xs) == 0 {
		return 0, 0
	}
	return xs[0].k, xs[0].v
}

func topErr(m map[string]int) (string, int) {
	type kv struct {
		k string
		v int
	}
	xs := []kv{}
	for k, v := range m {
		xs = append(xs, kv{k, v})
	}
	sort.Slice(xs, func(i, j int) bool { return xs[i].v > xs[j].v })
	if len(xs) == 0 {
		return "", 0
	}
	return xs[0].k, xs[0].v
}

func explainHTTP(code int) string {
	switch code {
	case 500:
		return "HTTP 500 means the server hit an unhandled error — usually a code path that is not exercised by lower-load tests."
	case 502:
		return "HTTP 502 typically means an upstream service or proxy returned a bad response — check the layer between the load balancer and your app."
	case 503:
		return "HTTP 503 indicates the service is unavailable, often caused by saturated worker pools, queue overflow, or autoscaler lag."
	case 504:
		return "HTTP 504 means an upstream request timed out — find which dependency was slow when the test was running."
	case 429:
		return "HTTP 429 indicates rate limiting kicked in — that may be the system protecting itself, or a downstream API throttling you."
	default:
		return ""
	}
}

func explainErr(label string) string {
	switch {
	case strings.Contains(label, "timeout"):
		return "Timeouts mean the request took longer than your configured deadline. Either the server is slow or your timeout is too aggressive."
	case strings.Contains(label, "connection refused"):
		return "Connection refused means the server is not accepting new connections — check that the process is up and that you have not exhausted the listen backlog."
	case strings.Contains(label, "tls"):
		return "TLS errors usually mean a certificate mismatch, an SNI issue, or an expired cert."
	case strings.Contains(label, "EOF"), strings.Contains(label, "closed"):
		return "Connections being closed early often points at a load balancer killing slow requests, or the server crashing under load."
	}
	return ""
}
