package cost

import (
	"math"

	"github.com/gauravpatil97886/fluxprobe/internal/engine"
)

// MetricsFromResult derives a TestMetrics from a completed engine.Result.
func MetricsFromResult(r *engine.Result) TestMetrics {
	if r == nil {
		return TestMetrics{}
	}
	dur := r.EndedAt.Sub(r.StartedAt).Seconds()
	rps := 0.0
	if dur > 0 {
		rps = float64(r.Total) / dur
	}
	avgRespKB := 0.0
	if r.Ok > 0 {
		avgRespKB = float64(r.BytesIn) / float64(r.Ok) / 1024
	}
	errRate := 0.0
	if r.Total > 0 {
		errRate = float64(r.Failed) / float64(r.Total) * 100
	}
	return TestMetrics{
		AvgRPS:            rps,
		PeakRPS:           r.PeakRPS,
		AvgResponseSizeKB: avgRespKB,
		AvgLatencyMs:      r.Histogram.Mean() / 1000,
		P99LatencyMs:      float64(r.Histogram.ValueAtQuantile(99)) / 1000,
		ErrorRate:         errRate,
		TotalRequests:     r.Total,
		TotalDataMB:       float64(r.BytesIn) / (1024 * 1024),
		TestDurationSec:   int(dur),
	}
}

// DefaultInfra returns a sensible AWS starter config.
func DefaultInfra() InfraConfig {
	return InfraConfig{
		Provider:        AWS,
		ComputeTier:     "t3.large",
		ComputeCount:    1,
		DatabaseTier:    "db.t3.medium",
		DatabaseStorage: 100,
		LoadBalancer:    "alb",
		Region:          "us-east-1",
		CDNEnabled:      false,
		CacheEnabled:    false,
		CacheTier:       "cache.t3.small",
	}
}

// Project runs the full projection.
func Project(metrics TestMetrics, config InfraConfig) CostProjectionResult {
	proj := projectTraffic(metrics)
	res := CostProjectionResult{
		Config:     config,
		Metrics:    metrics,
		Projection: proj,
	}
	res.Current = computeCost(metrics, proj, config, 1)
	res.TwoX = computeCost(metrics, scale(proj, 2), config, 2)
	res.FiveX = computeCost(metrics, scale(proj, 5), config, 5)
	res.TenX = computeCost(metrics, scale(proj, 10), config, 10)
	res.Optimizations = GenerateOptimizations(res)
	res.Warnings = generateWarnings(res)
	return res
}

func projectTraffic(m TestMetrics) TrafficProjection {
	dailyReq := int64(m.AvgRPS * 86400)
	monthlyReq := dailyReq * 30
	dailyDataGB := (m.AvgResponseSizeKB / 1024) * float64(dailyReq) / 1024
	return TrafficProjection{
		DailyRequests:   dailyReq,
		MonthlyRequests: monthlyReq,
		DailyDataGB:     dailyDataGB,
		MonthlyDataGB:   dailyDataGB * 30,
		PeakRPS:         m.PeakRPS,
	}
}

func scale(p TrafficProjection, factor float64) TrafficProjection {
	return TrafficProjection{
		DailyRequests:   int64(float64(p.DailyRequests) * factor),
		MonthlyRequests: int64(float64(p.MonthlyRequests) * factor),
		DailyDataGB:     p.DailyDataGB * factor,
		MonthlyDataGB:   p.MonthlyDataGB * factor,
		PeakRPS:         p.PeakRPS * factor,
	}
}

// computeCost is the unit calculation for one traffic level.
func computeCost(m TestMetrics, proj TrafficProjection, cfg InfraConfig, factor float64) CostBreakdown {
	out := CostBreakdown{}

	// Compute scales linearly.
	count := math.Max(1, math.Ceil(float64(cfg.ComputeCount)*factor))
	out.ComputeMonthly = computeRate(cfg.Provider, cfg.ComputeTier) * HoursPerMonth * count

	// Database scales in tiers: bump up at 3x and 10x.
	if cfg.DatabaseTier != "" {
		dbTier := scaleDBTier(cfg.DatabaseTier, factor)
		dbRate := 0.0
		if cfg.Provider == AWS {
			dbRate = AWSRDSPricing[dbTier]
			if dbRate == 0 {
				dbRate = AWSRDSPricing[cfg.DatabaseTier]
			}
		} else {
			// Approximate non-AWS DB cost as 1.5x compute rate.
			dbRate = computeRate(cfg.Provider, cfg.ComputeTier) * 1.5
		}
		storage := float64(cfg.DatabaseStorage)
		if factor > 5 {
			storage *= 1.5
		}
		out.DatabaseMonthly = dbRate*HoursPerMonth + storage*AWSRDSStoragePerGB
	}

	// Load balancer.
	if cfg.LoadBalancer != "" && cfg.LoadBalancer != "none" {
		// Estimate LCUs from peak RPS at this scale: very rough heuristic.
		newConnPerSec := proj.PeakRPS / 100
		bytesPerSec := proj.PeakRPS * m.AvgResponseSizeKB * 1024
		lcus := math.Max(newConnPerSec/25, bytesPerSec/(1024*1024*1024))
		if lcus < 1 {
			lcus = 1
		}
		out.LoadBalancerMonthly = (lbBaseRate(cfg.Provider, cfg.LoadBalancer) +
			lcus*lbLCURate(cfg.Provider, cfg.LoadBalancer)) * HoursPerMonth
	}

	// Data transfer.
	transferGB := proj.MonthlyDataGB
	cdnGB := 0.0
	if cfg.CDNEnabled {
		cdnGB = transferGB * 0.80
		transferGB = transferGB * 0.20
		out.CDNMonthly = cdnGB * cdnRate(cfg.Provider)
	}
	out.DataTransferMonthly = transferGB * dataTransferRate(cfg.Provider)

	// Cache.
	if cfg.CacheEnabled {
		out.CacheMonthly = cacheRate(cfg.Provider, cfg.CacheTier) * HoursPerMonth
		// Cache reduces DB load by an assumed 40%.
		out.DatabaseMonthly *= 0.60
	}

	out.TotalMonthly = out.ComputeMonthly + out.DatabaseMonthly +
		out.LoadBalancerMonthly + out.DataTransferMonthly +
		out.CacheMonthly + out.CDNMonthly
	out.TotalYearly = out.TotalMonthly * 12
	if proj.MonthlyRequests > 0 {
		out.CostPerMillionReqs = out.TotalMonthly / (float64(proj.MonthlyRequests) / 1_000_000)
	}
	return out
}

// scaleDBTier promotes the DB tier as load grows.
func scaleDBTier(tier string, factor float64) string {
	ladder := []string{
		"db.t3.micro", "db.t3.small", "db.t3.medium", "db.t3.large",
		"db.m5.large", "db.m5.xlarge", "db.m5.2xlarge",
		"db.r5.large", "db.r5.xlarge", "db.r5.2xlarge",
	}
	idx := -1
	for i, t := range ladder {
		if t == tier {
			idx = i
			break
		}
	}
	if idx < 0 {
		return tier
	}
	switch {
	case factor >= 10:
		idx += 2
	case factor >= 3:
		idx++
	}
	if idx >= len(ladder) {
		idx = len(ladder) - 1
	}
	return ladder[idx]
}

func generateWarnings(r CostProjectionResult) []string {
	var ws []string
	if r.TenX.DataTransferMonthly > r.TenX.ComputeMonthly && r.TenX.DataTransferMonthly > 1000 {
		ws = append(ws, "Data transfer will be your primary scaling cost. At 10x traffic it represents $"+
			money(r.TenX.DataTransferMonthly)+"/mo. CDN is strongly advised.")
	}
	if r.Metrics.ErrorRate > 1 {
		ws = append(ws, "Error rate "+pct(r.Metrics.ErrorRate)+
			" detected during the test. Failed requests still consume compute and database resources — fixing them reduces wasted spend.")
	}
	if r.Metrics.AvgRPS > 0 && r.Current.TotalMonthly > 5000 {
		ws = append(ws, "Current monthly estimate already exceeds $5,000. Reserved-instance pricing or savings plans likely apply.")
	}
	return ws
}
