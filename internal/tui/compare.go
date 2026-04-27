package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gauravpatil97886/fluxprobe/internal/engine"
	"github.com/gauravpatil97886/fluxprobe/internal/logging"
	"github.com/gauravpatil97886/fluxprobe/internal/store"
)

// CompareModel is the side-by-side diff view.
type CompareModel struct {
	db       *store.DB
	a, b     *store.SavedRun
	loadErr  error
	width    int
	height   int
}

// NewCompareModel loads both runs from the store.
func NewCompareModel(db *store.DB, idA, idB string) *CompareModel {
	m := &CompareModel{db: db}
	if idA == "" || idB == "" {
		m.loadErr = fmt.Errorf("compare: need two run ids")
		return m
	}
	a, err := db.GetRun(context.Background(), idA)
	if err != nil {
		m.loadErr = fmt.Errorf("load A: %w", err)
		logging.L().Error("compare load A failed", "id", idA, "err", err)
		return m
	}
	b, err := db.GetRun(context.Background(), idB)
	if err != nil {
		m.loadErr = fmt.Errorf("load B: %w", err)
		logging.L().Error("compare load B failed", "id", idB, "err", err)
		return m
	}
	m.a, m.b = a, b
	return m
}

// Init implements tea.Model.
func (m *CompareModel) Init() tea.Cmd { return nil }

// Update implements tea.Model.
func (m *CompareModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "h":
			return m, func() tea.Msg { return OpenHistoryMsg{} }
		case "b", "esc", "backspace":
			return m, func() tea.Msg { return OpenSetupMsg{} }
		}
	}
	return m, nil
}

// View implements tea.Model.
func (m *CompareModel) View() string {
	if m.loadErr != nil {
		return ErrorStyle.Render("✗ "+m.loadErr.Error()) + "\n" + HelpStyle.Render("q to quit")
	}
	if m.a == nil || m.b == nil {
		return DimStyle.Render("loading…")
	}
	a, b := m.a.Result, m.b.Result

	header := HeaderStyle.Render("FluxProbe ▸ Compare") + "  " +
		DimStyle.Render(m.a.Summary.ID[:8]+"  vs  "+m.b.Summary.ID[:8])

	var sb strings.Builder
	sb.WriteString(header + "\n\n")
	sb.WriteString(LabelStyle.Render(fmt.Sprintf("%-14s %-22s %-22s %-12s\n", "Metric", "Run A (baseline)", "Run B (current)", "Delta")))
	sb.WriteString(DimStyle.Render(strings.Repeat("─", 75)) + "\n")

	rows := []struct {
		name     string
		va, vb   float64
		fmtV     string
		regHigh  bool // higher is regression?
	}{
		{"p50", q(a, 50), q(b, 50), "%.0fms", true},
		{"p95", q(a, 95), q(b, 95), "%.0fms", true},
		{"p99", q(a, 99), q(b, 99), "%.0fms", true},
		{"p99.9", q(a, 99.9), q(b, 99.9), "%.0fms", true},
		{"Mean", a.Histogram.Mean() / 1000, b.Histogram.Mean() / 1000, "%.0fms", true},
		{"RPS", rps(a), rps(b), "%.0f", false},
		{"Error rate", errRate(a), errRate(b), "%.2f%%", true},
	}
	for _, r := range rows {
		delta := 0.0
		if r.va > 0 {
			delta = (r.vb - r.va) / r.va * 100
		}
		var deltaTag string
		switch {
		case r.regHigh && delta > 25:
			deltaTag = ErrorStyle.Render(fmt.Sprintf("%+.0f%% ✗", delta))
		case r.regHigh && delta > 10:
			deltaTag = WarnStyle.Render(fmt.Sprintf("%+.0f%% ⚠", delta))
		case !r.regHigh && delta < -25:
			deltaTag = ErrorStyle.Render(fmt.Sprintf("%+.0f%% ✗", delta))
		case !r.regHigh && delta < -10:
			deltaTag = WarnStyle.Render(fmt.Sprintf("%+.0f%% ⚠", delta))
		default:
			deltaTag = GoodStyle.Render(fmt.Sprintf("%+.0f%%", delta))
		}
		sb.WriteString(fmt.Sprintf("%-14s %-22s %-22s %s\n",
			LabelStyle.Render(r.name),
			ValueStyle.Render(fmt.Sprintf(r.fmtV, r.va)),
			ValueStyle.Render(fmt.Sprintf(r.fmtV, r.vb)),
			deltaTag,
		))
	}
	sb.WriteString("\n")
	sb.WriteString(SectionTitleStyle.Render("Summary") + "\n")
	sb.WriteString(ValueStyle.Render(diffNarrative(a, b)) + "\n\n")
	sb.WriteString(HelpStyle.Render("B: back · H: history · Q: quit"))
	return sb.String()
}

func q(r *engine.Result, p float64) float64 {
	return float64(r.Histogram.ValueAtQuantile(p)) / 1000.0
}
func rps(r *engine.Result) float64 {
	d := r.EndedAt.Sub(r.StartedAt).Seconds()
	if d <= 0 {
		return 0
	}
	return float64(r.Total) / d
}
func errRate(r *engine.Result) float64 {
	if r.Total == 0 {
		return 0
	}
	return float64(r.Failed) / float64(r.Total) * 100
}

func diffNarrative(a, b *engine.Result) string {
	pa, pb := q(a, 99), q(b, 99)
	if pa == 0 {
		return "Baseline has no p99 to compare against."
	}
	delta := (pb - pa) / pa * 100
	switch {
	case delta > 25:
		return fmt.Sprintf("Performance regressed significantly. p99 is %.0f%% worse — investigate recent deployments, dependency upgrades, or load changes.", delta)
	case delta > 10:
		return fmt.Sprintf("Mild regression: p99 climbed %.0f%%. Worth a quick look but not an emergency.", delta)
	case delta < -10:
		return fmt.Sprintf("Improvement: p99 dropped %.0f%%. Whatever changed, it helped.", -delta)
	default:
		return "Performance is essentially unchanged between the two runs."
	}
}
