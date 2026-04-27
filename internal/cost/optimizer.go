package cost

import (
	"fmt"
	"strings"
)

// GenerateOptimizations inspects the projection and returns a prioritized
// list of recommendations.
func GenerateOptimizations(r CostProjectionResult) []Optimization {
	out := []Optimization{}
	cur := r.Current
	cfg := r.Config

	// 1. Data transfer dominates → CDN.
	if cur.TotalMonthly > 0 && cur.DataTransferMonthly/cur.TotalMonthly > 0.30 && !cfg.CDNEnabled {
		saving := cur.DataTransferMonthly * 0.70
		out = append(out, Optimization{
			Title:         "Add CDN layer",
			Description:   "Data transfer is your largest cost component. A CDN like CloudFront/Cloud CDN/Azure CDN can serve cacheable responses from edge, reducing origin data transfer by roughly 60-80%.",
			MonthlySaving: saving,
			Effort:        "low",
			Impact:        fmt.Sprintf("Origin egress reduced ~70%%. Edge cache hit rate depends on cacheability of responses."),
		})
	}

	// 2. T-series / E-series compute and significant spend → Graviton/ARM.
	if (strings.HasPrefix(cfg.ComputeTier, "t3") || strings.HasPrefix(cfg.ComputeTier, "e2") ||
		strings.HasPrefix(cfg.ComputeTier, "m5") || strings.HasPrefix(cfg.ComputeTier, "c5")) &&
		cur.ComputeMonthly > 200 {
		saving := cur.ComputeMonthly * 0.20
		out = append(out, Optimization{
			Title:         "Switch to Graviton (ARM) instances",
			Description:   "Graviton3 instances (m6g, c6g, r6g) deliver the same throughput as x86 equivalents at ~20% lower cost for most Go workloads. Recompile with GOARCH=arm64 and benchmark before rollout.",
			MonthlySaving: saving,
			Effort:        "low",
			Impact:        "Same architecture, ARM binaries required.",
		})
	}

	// 3. Large responses, no compression.
	if r.Metrics.AvgResponseSizeKB > 10 && !cfg.Compressed {
		saving := cur.DataTransferMonthly * 0.65
		out = append(out, Optimization{
			Title:         "Enable gzip/brotli compression",
			Description:   fmt.Sprintf("Responses average %.1fKB with no compression detected. Enabling content compression typically cuts payload size by 60-70%%, slashing data-transfer costs.", r.Metrics.AvgResponseSizeKB),
			MonthlySaving: saving,
			Effort:        "low",
			Impact:        "CPU on origin slightly higher; bandwidth and TTFB both improve.",
		})
	}

	// 4. DB cost > compute cost → application caching.
	if cur.DatabaseMonthly > cur.ComputeMonthly && cur.DatabaseMonthly > 100 && !cfg.CacheEnabled {
		saving := cur.DatabaseMonthly * 0.40
		out = append(out, Optimization{
			Title:         "Add application-layer caching",
			Description:   "Database cost exceeds compute cost. Adding Redis/Memcached for frequently read data typically reduces database load 40-60%, allowing a smaller DB instance.",
			MonthlySaving: saving,
			Effort:        "medium",
			Impact:        "Cache invalidation strategy required; works best for read-heavy workloads.",
		})
	}

	// 5. Multiple instances without LB.
	if cfg.ComputeCount > 1 && (cfg.LoadBalancer == "" || cfg.LoadBalancer == "none") {
		out = append(out, Optimization{
			Title:         "Add load balancer",
			Description:   "Running multiple instances without a load balancer. ALB pricing is modest and gives you health checking and proper traffic distribution.",
			MonthlySaving: 0,
			Effort:        "low",
			Impact:        "Reliability win; cost neutral to slightly higher.",
		})
	}

	// 6. Right-sizing.
	if r.Metrics.PeakRPS < 100 &&
		(strings.HasPrefix(cfg.ComputeTier, "m5") || strings.HasPrefix(cfg.ComputeTier, "c5") ||
			strings.HasPrefix(cfg.ComputeTier, "n2") || strings.HasPrefix(cfg.ComputeTier, "D")) {
		saving := cur.ComputeMonthly * 0.40
		out = append(out, Optimization{
			Title:         "Right-size your instances",
			Description:   fmt.Sprintf("At %.0f peak RPS observed, a smaller instance tier handles this load. Oversized instances waste budget — start small and scale up only when CPU/memory force it.", r.Metrics.PeakRPS),
			MonthlySaving: saving,
			Effort:        "low",
			Impact:        "Less headroom for spikes; pair with auto-scaling.",
		})
	}

	// 7. Reserved instances.
	if cur.CostPerMillionReqs > 10 || cur.TotalMonthly > 1000 {
		saving := cur.TotalMonthly * 0.37
		out = append(out, Optimization{
			Title:         "Consider reserved instances or savings plans",
			Description:   fmt.Sprintf("At $%.0f/mo, 1-year reserved instances or compute savings plans typically save 35-40%% versus on-demand. The break-even is around $300/mo of steady spend.", cur.TotalMonthly),
			MonthlySaving: saving,
			Effort:        "low",
			Impact:        "Commitment for 1 or 3 years; cancellation flexibility varies by plan.",
		})
	}

	return out
}
