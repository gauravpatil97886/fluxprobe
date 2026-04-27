// Package export renders a saved test run plus optional cost projection to
// portable formats (HTML on disk, Slack-flavored markdown).
package export

import (
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gauravpatil97886/fluxprobe/internal/cost"
	"github.com/gauravpatil97886/fluxprobe/internal/engine"
	"github.com/gauravpatil97886/fluxprobe/internal/logging"
	"github.com/gauravpatil97886/fluxprobe/internal/report"
)

// WriteHTMLReport renders the run + cost projection to a self-contained HTML
// file in $TMPDIR/fluxprobe-<ts>.html (or $FLUXPROBE_EXPORT_DIR if set) and
// returns the absolute path.
func WriteHTMLReport(r *engine.Result, proj *cost.CostProjectionResult) (string, error) {
	if r == nil {
		return "", fmt.Errorf("html export: nil result")
	}
	dir := os.Getenv("FLUXPROBE_EXPORT_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create export dir %q: %w", dir, err)
	}
	name := fmt.Sprintf("fluxprobe-%s.html", time.Now().Format("20060102-150405"))
	path := filepath.Join(dir, name)

	summary := report.Generate(r)
	data := newPageData(r, summary, proj)

	tmpl, err := template.New("report").Funcs(template.FuncMap{
		"money":   func(v float64) string { return cost.Money(v) },
		"perMo":   func(v float64) string { return cost.MoneyPerMo(v) },
		"percent": func(v float64) string { return fmt.Sprintf("%.2f%%", v) },
	}).Parse(htmlTemplate)
	if err != nil {
		return "", fmt.Errorf("parse template: %w", err)
	}
	f, err := os.Create(path)
	if err != nil {
		return "", fmt.Errorf("create %q: %w", path, err)
	}
	defer f.Close()
	if err := tmpl.Execute(f, data); err != nil {
		return "", fmt.Errorf("render template: %w", err)
	}
	logging.L().Info("html report written", "path", path)
	return path, nil
}

type pageData struct {
	Title         string
	Verdict       string
	GeneratedAt   string
	URL           string
	Method        string
	Mode          string
	DurationS     int
	Total         int64
	OK            int64
	Failed        int64
	RPS           float64
	P50, P95, P99 float64
	ErrRate       float64
	Paragraphs    []string
	Recs          []string
	SLO           []report.SLOCheck
	Anomalies     []anomalyRow
	HasCost       bool
	Cost          *costView
}

type anomalyRow struct {
	AtSec   int
	Kind    string
	Message string
}

type costView struct {
	Provider     string
	Compute      string
	ComputeCount int
	Database     string
	LoadBalancer string
	CDN          string
	Cache        string

	Current   cost.CostBreakdown
	TwoX      cost.CostBreakdown
	FiveX     cost.CostBreakdown
	TenX      cost.CostBreakdown
	BarSVG    template.HTML
	Optimizations []cost.Optimization
	TotalSavings  float64
	Warnings      []string
}

func newPageData(r *engine.Result, s report.Summary, proj *cost.CostProjectionResult) pageData {
	dur := r.EndedAt.Sub(r.StartedAt).Seconds()
	rps := 0.0
	if dur > 0 {
		rps = float64(r.Total) / dur
	}
	errRate := 0.0
	if r.Total > 0 {
		errRate = float64(r.Failed) / float64(r.Total) * 100
	}
	p := pageData{
		Title:       r.Config.Name,
		Verdict:     s.Verdict,
		GeneratedAt: time.Now().Format(time.RFC3339),
		URL:         r.Config.Request.URL,
		Method:      r.Config.Request.Method,
		Mode:        string(r.Config.Mode),
		DurationS:   int(dur),
		Total:       r.Total,
		OK:          r.Ok,
		Failed:      r.Failed,
		RPS:         rps,
		P50:         float64(r.Histogram.ValueAtQuantile(50)) / 1000,
		P95:         float64(r.Histogram.ValueAtQuantile(95)) / 1000,
		P99:         float64(r.Histogram.ValueAtQuantile(99)) / 1000,
		ErrRate:     errRate,
		Paragraphs:  s.Paragraphs,
		Recs:        s.Recommendations,
		SLO:         s.SLOChecks,
	}
	for _, a := range r.Anomalies {
		p.Anomalies = append(p.Anomalies, anomalyRow{
			AtSec: int(a.At.Seconds()), Kind: a.Kind, Message: a.Message,
		})
	}
	if proj != nil {
		cdn := "no"
		if proj.Config.CDNEnabled {
			cdn = "yes"
		}
		cache := "no"
		if proj.Config.CacheEnabled {
			cache = "yes (" + proj.Config.CacheTier + ")"
		}
		total := 0.0
		for _, o := range proj.Optimizations {
			total += o.MonthlySaving
		}
		p.HasCost = true
		p.Cost = &costView{
			Provider:      string(proj.Config.Provider),
			Compute:       proj.Config.ComputeTier,
			ComputeCount:  proj.Config.ComputeCount,
			Database:      proj.Config.DatabaseTier,
			LoadBalancer:  proj.Config.LoadBalancer,
			CDN:           cdn,
			Cache:         cache,
			Current:       proj.Current,
			TwoX:          proj.TwoX,
			FiveX:         proj.FiveX,
			TenX:          proj.TenX,
			BarSVG:        template.HTML(stackedBarSVG(proj.Current)),
			Optimizations: proj.Optimizations,
			TotalSavings:  total,
			Warnings:      proj.Warnings,
		}
	}
	return p
}

func stackedBarSVG(b cost.CostBreakdown) string {
	type seg struct {
		name  string
		val   float64
		color string
	}
	segs := []seg{
		{"Compute", b.ComputeMonthly, "#00D7FF"},
		{"Database", b.DatabaseMonthly, "#BD93F9"},
		{"Load Balancer", b.LoadBalancerMonthly, "#FFD700"},
		{"Data Transfer", b.DataTransferMonthly, "#FF79C6"},
		{"Cache", b.CacheMonthly, "#00FF87"},
		{"CDN", b.CDNMonthly, "#FFB86C"},
	}
	if b.TotalMonthly <= 0 {
		return `<svg width="600" height="40"></svg>`
	}
	var sb strings.Builder
	sb.WriteString(`<svg width="640" height="60" viewBox="0 0 640 60" xmlns="http://www.w3.org/2000/svg">`)
	x := 0.0
	for _, s := range segs {
		if s.val <= 0 {
			continue
		}
		w := s.val / b.TotalMonthly * 640
		fmt.Fprintf(&sb, `<rect x="%.1f" y="10" width="%.1f" height="32" fill="%s"><title>%s: %s/mo</title></rect>`,
			x, w, s.color, s.name, cost.Money(s.val))
		x += w
	}
	sb.WriteString(`</svg>`)
	return sb.String()
}

const htmlTemplate = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>FluxProbe — {{.Title}}</title>
<style>
  body{margin:0;background:#1E1E2E;color:#F8F8F2;font-family:ui-monospace,Menlo,Consolas,monospace;font-size:14px;line-height:1.5;}
  .wrap{max-width:960px;margin:32px auto;padding:0 24px;}
  h1{color:#FF79C6;margin-bottom:4px;}
  h2{color:#00D7FF;margin-top:32px;}
  .meta{color:#6272A4;margin-bottom:24px;}
  .badge{display:inline-block;padding:2px 10px;border-radius:4px;font-weight:bold;}
  .pass{background:#00FF87;color:#1E1E2E;}
  .fail{background:#FF5F5F;color:#F8F8F2;}
  table{width:100%;border-collapse:collapse;margin:12px 0;}
  th,td{text-align:left;padding:6px 10px;border-bottom:1px solid #2A2A3E;}
  th{color:#FF79C6;}
  td.num{text-align:right;font-variant-numeric:tabular-nums;}
  .good{color:#00FF87;}
  .warn{color:#FFD700;}
  .bad{color:#FF5F5F;}
  .effort-low{background:#00FF87;color:#1E1E2E;padding:1px 8px;border-radius:3px;font-size:11px;font-weight:bold;}
  .effort-medium{background:#FFD700;color:#1E1E2E;padding:1px 8px;border-radius:3px;font-size:11px;font-weight:bold;}
  .effort-high{background:#FF5F5F;color:#F8F8F2;padding:1px 8px;border-radius:3px;font-size:11px;font-weight:bold;}
  .opt{padding:10px 14px;background:#23233A;border-left:3px solid #00FF87;margin:8px 0;border-radius:4px;}
  .warning{padding:10px 14px;background:#3a3520;border-left:3px solid #FFD700;margin:8px 0;border-radius:4px;color:#FFD700;}
  p{color:#F8F8F2;}
</style>
</head>
<body>
<div class="wrap">
  <h1>FluxProbe — {{.Title}}</h1>
  <div class="meta">
    {{if eq .Verdict "PASSED"}}<span class="badge pass">PASSED</span>{{else}}<span class="badge fail">FAILED</span>{{end}}
    · {{.Method}} {{.URL}} · mode {{.Mode}} · {{.DurationS}}s · generated {{.GeneratedAt}}
  </div>

  <h2>Summary</h2>
  {{range .Paragraphs}}<p>{{.}}</p>{{end}}

  <h2>Headline numbers</h2>
  <table>
    <tr><th>Total</th><th>OK</th><th>Failed</th><th>RPS</th><th>p50</th><th>p95</th><th>p99</th><th>Errors</th></tr>
    <tr>
      <td class="num">{{.Total}}</td>
      <td class="num good">{{.OK}}</td>
      <td class="num bad">{{.Failed}}</td>
      <td class="num">{{printf "%.1f" .RPS}}</td>
      <td class="num">{{printf "%.0fms" .P50}}</td>
      <td class="num">{{printf "%.0fms" .P95}}</td>
      <td class="num">{{printf "%.0fms" .P99}}</td>
      <td class="num">{{percent .ErrRate}}</td>
    </tr>
  </table>

  {{if .SLO}}
  <h2>SLO verdict</h2>
  <table>
    <tr><th>Criterion</th><th>Threshold</th><th>Actual</th><th>Result</th></tr>
    {{range .SLO}}
    <tr>
      <td>{{.Name}}</td>
      <td>{{.Threshold}}</td>
      <td>{{.Actual}}</td>
      <td>{{if .Passed}}<span class="good">✓ pass</span>{{else}}<span class="bad">✗ fail</span>{{end}}</td>
    </tr>
    {{end}}
  </table>
  {{end}}

  {{if .Anomalies}}
  <h2>Anomalies</h2>
  <table>
    <tr><th>t</th><th>kind</th><th>detail</th></tr>
    {{range .Anomalies}}
    <tr><td>{{.AtSec}}s</td><td>{{.Kind}}</td><td>{{.Message}}</td></tr>
    {{end}}
  </table>
  {{end}}

  <h2>Recommendations</h2>
  <ul>{{range .Recs}}<li>{{.}}</li>{{end}}</ul>

  {{if .HasCost}}
  <h2>💰 Cost projection</h2>
  <p class="meta">{{.Cost.Provider}} · {{.Cost.Compute}} × {{.Cost.ComputeCount}} · DB {{.Cost.Database}} · LB {{.Cost.LoadBalancer}} · CDN {{.Cost.CDN}} · cache {{.Cost.Cache}}</p>
  <table>
    <tr><th></th><th>Current</th><th>2× traffic</th><th>5× traffic</th><th>10× traffic</th></tr>
    <tr><td>Compute</td>      <td class="num">{{perMo .Cost.Current.ComputeMonthly}}</td>     <td class="num">{{perMo .Cost.TwoX.ComputeMonthly}}</td>     <td class="num">{{perMo .Cost.FiveX.ComputeMonthly}}</td>     <td class="num">{{perMo .Cost.TenX.ComputeMonthly}}</td></tr>
    <tr><td>Database</td>     <td class="num">{{perMo .Cost.Current.DatabaseMonthly}}</td>    <td class="num">{{perMo .Cost.TwoX.DatabaseMonthly}}</td>    <td class="num">{{perMo .Cost.FiveX.DatabaseMonthly}}</td>    <td class="num">{{perMo .Cost.TenX.DatabaseMonthly}}</td></tr>
    <tr><td>Load Balancer</td><td class="num">{{perMo .Cost.Current.LoadBalancerMonthly}}</td><td class="num">{{perMo .Cost.TwoX.LoadBalancerMonthly}}</td><td class="num">{{perMo .Cost.FiveX.LoadBalancerMonthly}}</td><td class="num">{{perMo .Cost.TenX.LoadBalancerMonthly}}</td></tr>
    <tr><td>Data Transfer</td><td class="num">{{perMo .Cost.Current.DataTransferMonthly}}</td><td class="num">{{perMo .Cost.TwoX.DataTransferMonthly}}</td><td class="num">{{perMo .Cost.FiveX.DataTransferMonthly}}</td><td class="num">{{perMo .Cost.TenX.DataTransferMonthly}}</td></tr>
    <tr><td>Cache</td>        <td class="num">{{perMo .Cost.Current.CacheMonthly}}</td>       <td class="num">{{perMo .Cost.TwoX.CacheMonthly}}</td>       <td class="num">{{perMo .Cost.FiveX.CacheMonthly}}</td>       <td class="num">{{perMo .Cost.TenX.CacheMonthly}}</td></tr>
    <tr><td>CDN</td>          <td class="num">{{perMo .Cost.Current.CDNMonthly}}</td>         <td class="num">{{perMo .Cost.TwoX.CDNMonthly}}</td>         <td class="num">{{perMo .Cost.FiveX.CDNMonthly}}</td>         <td class="num">{{perMo .Cost.TenX.CDNMonthly}}</td></tr>
    <tr><th>Total</th>       <th class="num">{{perMo .Cost.Current.TotalMonthly}}</th>       <th class="num">{{perMo .Cost.TwoX.TotalMonthly}}</th>       <th class="num">{{perMo .Cost.FiveX.TotalMonthly}}</th>       <th class="num">{{perMo .Cost.TenX.TotalMonthly}}</th></tr>
    <tr><td>Yearly</td>       <td class="num">{{money .Cost.Current.TotalYearly}}</td>      <td class="num">{{money .Cost.TwoX.TotalYearly}}</td>       <td class="num">{{money .Cost.FiveX.TotalYearly}}</td>       <td class="num">{{money .Cost.TenX.TotalYearly}}</td></tr>
    <tr><td>Per million reqs</td><td class="num">{{money .Cost.Current.CostPerMillionReqs}}</td><td class="num">{{money .Cost.TwoX.CostPerMillionReqs}}</td><td class="num">{{money .Cost.FiveX.CostPerMillionReqs}}</td><td class="num">{{money .Cost.TenX.CostPerMillionReqs}}</td></tr>
  </table>

  <p>Cost composition (current load):</p>
  {{.Cost.BarSVG}}

  {{if .Cost.Optimizations}}
  <h3>Optimizations</h3>
  {{range .Cost.Optimizations}}
  <div class="opt">
    <strong>{{.Title}}</strong>
    <span class="effort-{{.Effort}}">{{.Effort}}</span>
    <span class="good">— save {{perMo .MonthlySaving}}</span>
    <p>{{.Description}}</p>
  </div>
  {{end}}
  <p class="good"><strong>Total potential savings: {{perMo .Cost.TotalSavings}} ({{money .Cost.TotalSavings}}× 12/yr)</strong></p>
  {{end}}

  {{if .Cost.Warnings}}
  <h3>Cost warnings</h3>
  {{range .Cost.Warnings}}<div class="warning">⚠ {{.}}</div>{{end}}
  {{end}}
  {{end}}
</div>
</body>
</html>
`
