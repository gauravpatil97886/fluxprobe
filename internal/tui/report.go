package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/guptarohit/asciigraph"

	"github.com/gauravpatil97886/fluxprobe/internal/cost"
	"github.com/gauravpatil97886/fluxprobe/internal/engine"
	"github.com/gauravpatil97886/fluxprobe/internal/logging"
	"github.com/gauravpatil97886/fluxprobe/internal/report"
	"github.com/gauravpatil97886/fluxprobe/internal/store"
)

// ReportModel is the post-test report.
type ReportModel struct {
	db       *store.DB
	result   *engine.Result
	summary  report.Summary
	loadID   string
	saved    bool
	statusMsg string
	vp       viewport.Model
	width    int
	height   int
	loadErr  error
}

// NewReportModel builds a report from an in-memory result.
func NewReportModel(db *store.DB, r *engine.Result) *ReportModel {
	m := &ReportModel{db: db, result: r, vp: viewport.New(80, 20)}
	if r != nil {
		m.summary = report.Generate(r)
	}
	return m
}

// NewReportModelFromStore loads a saved run by id.
func NewReportModelFromStore(db *store.DB, id string) *ReportModel {
	m := &ReportModel{db: db, loadID: id, vp: viewport.New(80, 20)}
	saved, err := db.GetRun(context.Background(), id)
	if err != nil {
		m.loadErr = err
		logging.L().Error("load run failed", "id", id, "err", err)
		return m
	}
	m.result = saved.Result
	m.summary = report.Generate(saved.Result)
	m.saved = true
	return m
}

// Init implements tea.Model.
func (m *ReportModel) Init() tea.Cmd {
	m.vp.SetContent(m.body())
	return nil
}

// Update implements tea.Model.
func (m *ReportModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.vp.Width = msg.Width - 4
		m.vp.Height = msg.Height - 6
		m.vp.SetContent(m.body())
		return m, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "b", "esc", "backspace":
			return m, func() tea.Msg { return OpenSetupMsg{} }
		case "h":
			return m, func() tea.Msg { return OpenHistoryMsg{} }
		case "s":
			return m, m.saveCmd()
		case "c":
			r := m.result
			return m, func() tea.Msg { return OpenCostMsg{Result: r} }
		}
	}
	var cmd tea.Cmd
	m.vp, cmd = m.vp.Update(msg)
	return m, cmd
}

func (m *ReportModel) saveCmd() tea.Cmd {
	return func() tea.Msg {
		if m.result == nil {
			return nil
		}
		if m.saved {
			m.statusMsg = "✓ already saved"
			return nil
		}
		id, err := m.db.SaveRun(context.Background(), m.result.Config.Name, m.result)
		if err != nil {
			m.statusMsg = "✗ save failed: " + err.Error()
			logging.L().Error("save run failed", "err", err)
			return nil
		}
		m.saved = true
		m.loadID = id
		m.statusMsg = "✓ saved as " + id[:8]
		return nil
	}
}

// View implements tea.Model.
func (m *ReportModel) View() string {
	if m.loadErr != nil {
		return ErrorStyle.Render("✗ failed to load report: "+m.loadErr.Error()) + "\n" +
			HelpStyle.Render("press q to quit")
	}
	if m.result == nil {
		return DimStyle.Render("no report yet")
	}

	verdict := BadgePassStyle.Render(" PASSED ")
	if m.summary.Verdict == "FAILED" {
		verdict = BadgeFailStyle.Render(" FAILED ")
	}
	header := HeaderStyle.Render("FluxProbe ▸ Report") + "  " + verdict + "  " +
		DimStyle.Render(m.summary.Headline)

	help := HelpStyle.Render("S: save · C: cost projection · B: back · H: history · ↑↓: scroll · Q: quit")
	if m.statusMsg != "" {
		help = lipgloss.JoinHorizontal(lipgloss.Top, HelpStyle.Render(m.statusMsg), "   ", help)
	}

	return strings.Join([]string{header, "", m.vp.View(), "", help}, "\n")
}

func (m *ReportModel) body() string {
	r := m.result
	w := m.vp.Width
	if w < 60 {
		w = 60
	}
	var sb strings.Builder

	// 1 — header
	sb.WriteString(SectionTitleStyle.Render("1. Test") + "\n")
	sb.WriteString(LabelStyle.Render("Name:     ") + ValueStyle.Render(r.Config.Name) + "\n")
	sb.WriteString(LabelStyle.Render("URL:      ") + ValueStyle.Render(r.Config.Request.URL) + "\n")
	sb.WriteString(LabelStyle.Render("Method:   ") + ValueStyle.Render(r.Config.Request.Method) + "\n")
	sb.WriteString(LabelStyle.Render("Mode:     ") + ValueStyle.Render(string(r.Config.Mode)) + "\n")
	sb.WriteString(LabelStyle.Render("Duration: ") + ValueStyle.Render(fmt.Sprintf("%.0fs", r.EndedAt.Sub(r.StartedAt).Seconds())) + "\n")
	sb.WriteString(LabelStyle.Render("Started:  ") + ValueStyle.Render(r.StartedAt.Format("2006-01-02 15:04:05")) + "\n\n")

	// 2 — summary
	sb.WriteString(SectionTitleStyle.Render("2. Summary") + "\n")
	for _, p := range m.summary.Paragraphs {
		sb.WriteString(ValueStyle.Render(p) + "\n\n")
	}

	// 3 — latency table
	sb.WriteString(SectionTitleStyle.Render("3. Latency breakdown") + "\n")
	sb.WriteString(latencyTable(r) + "\n\n")

	// 4 — connection timing
	sb.WriteString(SectionTitleStyle.Render("4. Connection timing") + "\n")
	sb.WriteString(connectionTable(r) + "\n\n")

	// 5 — throughput
	sb.WriteString(SectionTitleStyle.Render("5. Throughput") + "\n")
	dur := r.EndedAt.Sub(r.StartedAt).Seconds()
	rps := 0.0
	if dur > 0 {
		rps = float64(r.Total) / dur
	}
	sb.WriteString(LabelStyle.Render("Avg RPS:    ") + ValueStyle.Render(fmt.Sprintf("%.1f", rps)) + "\n")
	sb.WriteString(LabelStyle.Render("Peak RPS:   ") + ValueStyle.Render(fmt.Sprintf("%.0f", r.PeakRPS)) + "\n")
	sb.WriteString(LabelStyle.Render("Total:      ") + ValueStyle.Render(fmt.Sprintf("%d requests", r.Total)) + "\n")
	sb.WriteString(LabelStyle.Render("Data in:    ") + ValueStyle.Render(humanBytes(r.BytesIn)) + "\n\n")
	if len(r.RPSSeries) > 1 {
		gw := w - 6
		if gw < 30 {
			gw = 30
		}
		gr := asciigraph.Plot(r.RPSSeries, asciigraph.Width(gw), asciigraph.Height(6))
		sb.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(ColorCyan)).Render(gr) + "\n\n")
	}

	// 6 — errors
	sb.WriteString(SectionTitleStyle.Render("6. Errors") + "\n")
	if r.Failed == 0 && len(r.Errors) == 0 {
		sb.WriteString(GoodStyle.Render("No errors observed.") + "\n\n")
	} else {
		sb.WriteString(errorTable(r) + "\n\n")
	}

	// 7 — anomalies
	sb.WriteString(SectionTitleStyle.Render("7. Anomalies") + "\n")
	if len(r.Anomalies) == 0 {
		sb.WriteString(GoodStyle.Render("No anomalies detected.") + "\n\n")
	} else {
		for _, a := range r.Anomalies {
			sb.WriteString(WarnStyle.Render(fmt.Sprintf("⚠ t=%ds  ", int(a.At.Seconds()))) +
				ValueStyle.Render(a.Message) + "\n")
		}
		sb.WriteString("\n")
	}

	// 8a — cost teaser
	sb.WriteString(SectionTitleStyle.Render("8. Cost projection") + "\n")
	metrics := cost.MetricsFromResult(r)
	cp := cost.Project(metrics, cost.DefaultInfra())
	biggest := struct {
		name string
		val  float64
	}{}
	for _, c := range []struct {
		name string
		val  float64
	}{
		{"Compute", cp.Current.ComputeMonthly},
		{"Database", cp.Current.DatabaseMonthly},
		{"Load Balancer", cp.Current.LoadBalancerMonthly},
		{"Data Transfer", cp.Current.DataTransferMonthly},
		{"Cache", cp.Current.CacheMonthly},
		{"CDN", cp.Current.CDNMonthly},
	} {
		if c.val > biggest.val {
			biggest = c
		}
	}
	savings := 0.0
	for _, o := range cp.Optimizations {
		savings += o.MonthlySaving
	}
	sb.WriteString(LabelStyle.Render("Monthly at current load: ") + ValueStyle.Render(cost.MoneyPerMo(cp.Current.TotalMonthly)) + "\n")
	sb.WriteString(LabelStyle.Render("At 2× traffic:           ") + ValueStyle.Render(cost.MoneyPerMo(cp.TwoX.TotalMonthly)) + "\n")
	if cp.Current.TotalMonthly > 0 && biggest.val > 0 {
		sb.WriteString(LabelStyle.Render("Primary cost driver:     ") +
			ValueStyle.Render(fmt.Sprintf("%s (%.0f%%)", biggest.name, biggest.val/cp.Current.TotalMonthly*100)) + "\n")
	}
	if savings > 0 {
		sb.WriteString(LabelStyle.Render("Potential savings:       ") + GoodStyle.Render(cost.MoneyPerMo(savings)) + "\n")
	}
	sb.WriteString(DimStyle.Render("                         press C for full cost breakdown") + "\n\n")

	// 8 — recommendations
	sb.WriteString(SectionTitleStyle.Render("9. Recommendations") + "\n")
	for _, rec := range m.summary.Recommendations {
		sb.WriteString(LabelStyle.Render("• ") + ValueStyle.Render(rec) + "\n")
	}
	sb.WriteString("\n")

	// 10 — SLO verdict
	sb.WriteString(SectionTitleStyle.Render("10. SLO verdict") + "\n")
	if len(m.summary.SLOChecks) == 0 {
		sb.WriteString(DimStyle.Render("No SLO criteria defined.") + "\n")
	} else {
		for _, c := range m.summary.SLOChecks {
			tag := GoodStyle.Render("✓ pass")
			if !c.Passed {
				tag = ErrorStyle.Render("✗ fail")
			}
			sb.WriteString(fmt.Sprintf("%s  %-22s  threshold %-12s  actual %-12s\n",
				tag,
				LabelStyle.Render(c.Name),
				DimStyle.Render(c.Threshold),
				ValueStyle.Render(c.Actual),
			))
		}
	}
	return sb.String()
}

func latencyTable(r *engine.Result) string {
	rows := []struct {
		label string
		val   float64
	}{
		{"p50", float64(r.Histogram.ValueAtQuantile(50)) / 1000},
		{"p75", float64(r.Histogram.ValueAtQuantile(75)) / 1000},
		{"p90", float64(r.Histogram.ValueAtQuantile(90)) / 1000},
		{"p95", float64(r.Histogram.ValueAtQuantile(95)) / 1000},
		{"p99", float64(r.Histogram.ValueAtQuantile(99)) / 1000},
		{"p99.9", float64(r.Histogram.ValueAtQuantile(99.9)) / 1000},
		{"max", float64(r.Histogram.Max()) / 1000},
		{"mean", r.Histogram.Mean() / 1000},
	}
	var sb strings.Builder
	sb.WriteString(LabelStyle.Render(fmt.Sprintf("%-10s %-12s %-10s\n", "Metric", "Value", "Status")))
	sb.WriteString(DimStyle.Render(strings.Repeat("─", 36)) + "\n")
	thr := r.Config.SLO.MaxP99Ms
	for _, row := range rows {
		status := GoodStyle.Render("✓ Good")
		if thr > 0 {
			switch row.label {
			case "p99":
				if row.val > thr {
					status = ErrorStyle.Render("✗ SLO Breach")
				}
			case "p99.9":
				if row.val > 2*thr {
					status = ErrorStyle.Render("✗ High")
				}
			case "max":
				if row.val > 5*thr {
					status = ErrorStyle.Render("✗ High")
				}
			}
		}
		sb.WriteString(fmt.Sprintf("%-10s %-12s %s\n",
			LabelStyle.Render(row.label),
			ValueStyle.Render(fmt.Sprintf("%.0fms", row.val)),
			status))
	}
	return sb.String()
}

func connectionTable(r *engine.Result) string {
	rows := []struct {
		label, key string
	}{
		{"DNS Resolution", "dns"},
		{"TCP Connect", "tcp"},
		{"TLS Handshake", "tls"},
		{"Time to First Byte", "ttfb"},
		{"Content Transfer", "transfer"},
	}
	var sb strings.Builder
	sb.WriteString(LabelStyle.Render(fmt.Sprintf("%-22s %-10s %-10s\n", "Phase", "Avg", "p95")))
	sb.WriteString(DimStyle.Render(strings.Repeat("─", 46)) + "\n")
	for _, row := range rows {
		h := r.TimingHist[row.key]
		if h == nil || h.TotalCount() == 0 {
			sb.WriteString(fmt.Sprintf("%-22s %-10s %-10s\n",
				LabelStyle.Render(row.label),
				DimStyle.Render("—"),
				DimStyle.Render("—")))
			continue
		}
		avg := h.Mean() / 1000
		p95 := float64(h.ValueAtQuantile(95)) / 1000
		sb.WriteString(fmt.Sprintf("%-22s %-10s %-10s\n",
			LabelStyle.Render(row.label),
			ValueStyle.Render(fmt.Sprintf("%.1fms", avg)),
			ValueStyle.Render(fmt.Sprintf("%.1fms", p95))))
	}
	return sb.String()
}

func errorTable(r *engine.Result) string {
	type kv struct {
		k string
		v int
	}
	xs := []kv{}
	for k, v := range r.Errors {
		xs = append(xs, kv{k, v})
	}
	sort.Slice(xs, func(i, j int) bool { return xs[i].v > xs[j].v })

	var sb strings.Builder
	sb.WriteString(LabelStyle.Render(fmt.Sprintf("%-30s %-8s %-8s\n", "Error", "Count", "% total")))
	sb.WriteString(DimStyle.Render(strings.Repeat("─", 50)) + "\n")
	for _, x := range xs {
		pct := 0.0
		if r.Total > 0 {
			pct = float64(x.v) / float64(r.Total) * 100
		}
		sb.WriteString(fmt.Sprintf("%-30s %-8s %-8s\n",
			ErrorStyle.Render(x.k),
			ValueStyle.Render(fmt.Sprintf("%d", x.v)),
			ValueStyle.Render(fmt.Sprintf("%.2f%%", pct))))
	}
	return sb.String()
}
