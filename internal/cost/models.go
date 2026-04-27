// Package cost projects monthly/yearly infrastructure cost from a load-test
// result and surfaces optimization opportunities. All pricing is hardcoded
// from public AWS/GCP/Azure pricing pages — no external API calls.
package cost

// CloudProvider identifies the target cloud.
type CloudProvider string

const (
	AWS   CloudProvider = "aws"
	GCP   CloudProvider = "gcp"
	Azure CloudProvider = "azure"
)

// InfraConfig describes the assumed deployment shape.
type InfraConfig struct {
	Provider        CloudProvider
	ComputeTier     string // instance type e.g. t3.large
	ComputeCount    int    // number of instances
	DatabaseTier    string // rds tier or blank
	DatabaseStorage int    // GB
	LoadBalancer    string // "alb" | "nlb" | "none"
	Region          string // us-east-1 etc
	CDNEnabled      bool
	CacheEnabled    bool
	CacheTier       string // e.g. "cache.t3.small"
	Compressed      bool   // whether responses use gzip/brotli
}

// TestMetrics is the load-test summary that feeds the projector.
type TestMetrics struct {
	AvgRPS            float64
	PeakRPS           float64
	AvgResponseSizeKB float64
	AvgLatencyMs      float64
	P99LatencyMs      float64
	ErrorRate         float64
	TotalRequests     int64
	TotalDataMB       float64
	TestDurationSec   int
}

// TrafficProjection extrapolates the test metrics to monthly volume.
type TrafficProjection struct {
	DailyRequests   int64
	MonthlyRequests int64
	DailyDataGB     float64
	MonthlyDataGB   float64
	PeakRPS         float64
}

// CostBreakdown is one column of the projection table.
type CostBreakdown struct {
	ComputeMonthly      float64
	DatabaseMonthly     float64
	LoadBalancerMonthly float64
	DataTransferMonthly float64
	CacheMonthly        float64
	CDNMonthly          float64
	TotalMonthly        float64
	TotalYearly         float64
	CostPerMillionReqs  float64
}

// CostProjectionResult is what Project returns.
type CostProjectionResult struct {
	Config        InfraConfig
	Metrics       TestMetrics
	Projection    TrafficProjection
	Current       CostBreakdown
	TwoX          CostBreakdown
	FiveX         CostBreakdown
	TenX          CostBreakdown
	Optimizations []Optimization
	Warnings      []string
}

// Optimization is a single recommendation with a dollar value.
type Optimization struct {
	Title         string
	Description   string
	MonthlySaving float64
	Effort        string // "low" | "medium" | "high"
	Impact        string
}

// HoursPerMonth is the AWS-standard 730 used across providers.
const HoursPerMonth = 730.0
