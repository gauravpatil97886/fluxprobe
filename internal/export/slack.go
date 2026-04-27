package export

import (
	"fmt"
	"sort"
	"strings"

	"github.com/gauravpatil97886/fluxprobe/internal/cost"
	"github.com/gauravpatil97886/fluxprobe/internal/engine"
	"github.com/gauravpatil97886/fluxprobe/internal/report"
)

// SlackSummary returns a Slack-flavored markdown summary of a run, with the
// cost projection appended when one is provided.
func SlackSummary(r *engine.Result, proj *cost.CostProjectionResult) string {
	if r == nil {
		return ""
	}
	s := report.Generate(r)
	dur := r.EndedAt.Sub(r.StartedAt).Seconds()
	rps := 0.0
	if dur > 0 {
		rps = float64(r.Total) / dur
	}
	errRate := 0.0
	if r.Total > 0 {
		errRate = float64(r.Failed) / float64(r.Total) * 100
	}
	p99 := float64(r.Histogram.ValueAtQuantile(99)) / 1000

	verdictEmoji := ":white_check_mark:"
	if s.Verdict == "FAILED" {
		verdictEmoji = ":x:"
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "*FluxProbe — %s* %s\n", r.Config.Name, verdictEmoji)
	fmt.Fprintf(&sb, "%s `%s` · mode `%s` · %ds\n",
		r.Config.Request.Method, r.Config.Request.URL, r.Config.Mode, int(dur))
	fmt.Fprintf(&sb, "• %.0f req/s · p99 *%.0fms* · errors *%.2f%%*\n",
		rps, p99, errRate)

	if proj != nil {
		biggest := biggestComponent(proj.Current)
		fmt.Fprintf(&sb, "\n*💰 Cost Projection*\n")
		fmt.Fprintf(&sb, "• Current load: *%s*\n", cost.MoneyPerMo(proj.Current.TotalMonthly))
		fmt.Fprintf(&sb, "• At 2x traffic: *%s*\n", cost.MoneyPerMo(proj.TwoX.TotalMonthly))
		if biggest.name != "" {
			pct := biggest.val / proj.Current.TotalMonthly * 100
			fmt.Fprintf(&sb, "• Biggest cost: *%s* (%.0f%%)\n", biggest.name, pct)
		}
		if len(proj.Optimizations) > 0 {
			topOpt := proj.Optimizations[0]
			for _, o := range proj.Optimizations {
				if o.MonthlySaving > topOpt.MonthlySaving {
					topOpt = o
				}
			}
			if topOpt.MonthlySaving > 0 {
				fmt.Fprintf(&sb, "• Quick win: %s → save *%s*\n",
					topOpt.Title, cost.MoneyPerMo(topOpt.MonthlySaving))
			}
		}
	}
	return sb.String()
}

type costComponent struct {
	name string
	val  float64
}

func biggestComponent(b cost.CostBreakdown) costComponent {
	rows := []costComponent{
		{"Compute", b.ComputeMonthly},
		{"Database", b.DatabaseMonthly},
		{"Load Balancer", b.LoadBalancerMonthly},
		{"Data Transfer", b.DataTransferMonthly},
		{"Cache", b.CacheMonthly},
		{"CDN", b.CDNMonthly},
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].val > rows[j].val })
	if len(rows) == 0 || rows[0].val <= 0 {
		return costComponent{}
	}
	return rows[0]
}
