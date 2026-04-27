package cost

// Pricing sourced from public AWS/GCP/Azure pricing pages.
// Last updated: Q1 2025. Run `make update-pricing` to refresh.

// AWSEC2Pricing is on-demand Linux $/hour in us-east-1.
var AWSEC2Pricing = map[string]float64{
	"t3.nano":     0.0052,
	"t3.micro":    0.0104,
	"t3.small":    0.0208,
	"t3.medium":   0.0416,
	"t3.large":    0.0832,
	"t3.xlarge":   0.1664,
	"t3.2xlarge":  0.3328,
	"t3a.nano":    0.0047,
	"t3a.micro":   0.0094,
	"t3a.small":   0.0188,
	"t3a.medium":  0.0376,
	"t3a.large":   0.0752,
	"t3a.xlarge":  0.1504,
	"t3a.2xlarge": 0.3008,
	"m5.large":    0.096,
	"m5.xlarge":   0.192,
	"m5.2xlarge":  0.384,
	"m5.4xlarge":  0.768,
	"m5.8xlarge":  1.536,
	"m6g.large":   0.077,
	"m6g.xlarge":  0.154,
	"m6g.2xlarge": 0.308,
	"m6g.4xlarge": 0.616,
	"c5.large":    0.085,
	"c5.xlarge":   0.170,
	"c5.2xlarge":  0.340,
	"c5.4xlarge":  0.680,
	"c6g.large":   0.068,
	"c6g.xlarge":  0.136,
	"c6g.2xlarge": 0.272,
	"r5.large":    0.126,
	"r5.xlarge":   0.252,
	"r5.2xlarge":  0.504,
}

// AWSRDSPricing is on-demand MySQL/PostgreSQL $/hour in us-east-1.
var AWSRDSPricing = map[string]float64{
	"db.t3.micro":   0.017,
	"db.t3.small":   0.034,
	"db.t3.medium":  0.068,
	"db.t3.large":   0.136,
	"db.m5.large":   0.171,
	"db.m5.xlarge":  0.342,
	"db.m5.2xlarge": 0.684,
	"db.r5.large":   0.240,
	"db.r5.xlarge":  0.480,
	"db.r5.2xlarge": 0.960,
}

// AWSRDSStoragePerGB is gp2 storage per GB-month.
const AWSRDSStoragePerGB = 0.115

// AWSDataTransferPerGB is the simplified flat rate after first 10TB.
const AWSDataTransferPerGB = 0.09

// AWSALBBasePerHour is the ALB fixed hourly charge.
const AWSALBBasePerHour = 0.008

// AWSALBPerLCUPerHour is the per-LCU hourly rate for ALB.
const AWSALBPerLCUPerHour = 0.008

// AWSNLBBasePerHour is the NLB fixed hourly charge.
const AWSNLBBasePerHour = 0.006

// AWSNLBPerLCUPerHour is the per-LCU hourly rate for NLB.
const AWSNLBPerLCUPerHour = 0.006

// AWSElastiCachePricing is on-demand Redis $/hour in us-east-1.
var AWSElastiCachePricing = map[string]float64{
	"cache.t3.micro":  0.017,
	"cache.t3.small":  0.034,
	"cache.t3.medium": 0.068,
	"cache.m5.large":  0.156,
	"cache.m5.xlarge": 0.312,
}

// AWSCDNPerGB is CloudFront per GB out (first 10TB tier).
const AWSCDNPerGB = 0.0085

// GCPComputePricing is on-demand $/hour in us-central1.
var GCPComputePricing = map[string]float64{
	"e2-micro":      0.0084,
	"e2-small":      0.0168,
	"e2-medium":     0.0335,
	"e2-standard-2": 0.0671,
	"e2-standard-4": 0.1342,
	"e2-standard-8": 0.2684,
	"n2-standard-2": 0.0971,
	"n2-standard-4": 0.1942,
	"n2-standard-8": 0.3885,
	"c2-standard-4": 0.2088,
	"c2-standard-8": 0.4176,
}

// GCPDataTransferPerGB is internet egress.
const GCPDataTransferPerGB = 0.08

// GCPLoadBalancerBase is GCLB forwarding-rule hourly base.
const GCPLoadBalancerBase = 0.008

// GCPCDNPerGB is Cloud CDN egress per GB.
const GCPCDNPerGB = 0.0075

// AzureComputePricing is pay-as-you-go $/hour in East US.
var AzureComputePricing = map[string]float64{
	"B1s":    0.0104,
	"B1ms":   0.0207,
	"B2s":    0.0416,
	"B2ms":   0.0832,
	"D2s_v3": 0.096,
	"D4s_v3": 0.192,
	"D8s_v3": 0.384,
	"F2s_v2": 0.085,
	"F4s_v2": 0.169,
	"F8s_v2": 0.338,
}

// AzureDataTransferPerGB is bandwidth out (first 10TB).
const AzureDataTransferPerGB = 0.087

// AzureLoadBalancerBase is Standard Load Balancer hourly base.
const AzureLoadBalancerBase = 0.005

// AzureCDNPerGB is Azure CDN per GB out.
const AzureCDNPerGB = 0.0075

// computeRate returns the per-hour compute price for the given provider/tier,
// falling back to a sensible default if the tier is unknown.
func computeRate(provider CloudProvider, tier string) float64 {
	switch provider {
	case GCP:
		if v, ok := GCPComputePricing[tier]; ok {
			return v
		}
		return GCPComputePricing["e2-standard-2"]
	case Azure:
		if v, ok := AzureComputePricing[tier]; ok {
			return v
		}
		return AzureComputePricing["D2s_v3"]
	default:
		if v, ok := AWSEC2Pricing[tier]; ok {
			return v
		}
		return AWSEC2Pricing["t3.large"]
	}
}

func dataTransferRate(provider CloudProvider) float64 {
	switch provider {
	case GCP:
		return GCPDataTransferPerGB
	case Azure:
		return AzureDataTransferPerGB
	default:
		return AWSDataTransferPerGB
	}
}

func cdnRate(provider CloudProvider) float64 {
	switch provider {
	case GCP:
		return GCPCDNPerGB
	case Azure:
		return AzureCDNPerGB
	default:
		return AWSCDNPerGB
	}
}

func lbBaseRate(provider CloudProvider, kind string) float64 {
	switch provider {
	case GCP:
		return GCPLoadBalancerBase
	case Azure:
		return AzureLoadBalancerBase
	default:
		switch kind {
		case "nlb":
			return AWSNLBBasePerHour
		case "alb", "":
			return AWSALBBasePerHour
		}
		return 0
	}
}

func lbLCURate(provider CloudProvider, kind string) float64 {
	switch provider {
	case AWS:
		if kind == "nlb" {
			return AWSNLBPerLCUPerHour
		}
		return AWSALBPerLCUPerHour
	default:
		return 0
	}
}

func cacheRate(provider CloudProvider, tier string) float64 {
	switch provider {
	case AWS:
		if v, ok := AWSElastiCachePricing[tier]; ok {
			return v
		}
		return AWSElastiCachePricing["cache.t3.small"]
	}
	// Approximate same rate for GCP/Azure managed caches.
	return 0.034
}
