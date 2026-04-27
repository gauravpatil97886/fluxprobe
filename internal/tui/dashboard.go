package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/guptarohit/asciigraph"

	"github.com/gauravpatil97886/fluxprobe/internal/engine"
	"github.com/gauravpatil97886/fluxprobe/internal/logging"
)

// DashboardModel renders the live test view.
type DashboardModel struct {
	cfg    engine.Config
	eng    *engine.Engine
	cancel context.CancelFunc

	rps       []float64
	p99       []float64
	snap      engine.LiveSnapshot
	anomalies []engine.Anomaly

	progress     progress.Model
	startedAt    time.Time
	hideCharts   bool
	finished     bool
	finalResult  *engine.Result
	error        error

	width, height int
}

// NewDashboardModel builds the live view.
func NewDashboardModel(eng *engine.Engine, cfg engine.Config) *DashboardModel {
	p := progress.New(
		progress.WithGradient(ColorCyan, ColorMagenta),
		progress.WithoutPercentage(),
	)
	return &DashboardModel{cfg: cfg, eng: eng, progress: p}
}

// --- bubbletea messages ---

type liveTickMsg struct{ Snap engine.LiveSnapshot }
type anomalyTickMsg struct{ Event engine.AnomalyEvent }
type engineDoneMsg struct {
	Result *engine.Result
	Err    error
}

// Init implements tea.Model.
func (m *DashboardModel) Init() tea.Cmd {
	m.startedAt = time.Now()
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	go func() {
		res, err := m.eng.Run(ctx)
		if err != nil {
			logging.L().Error("engine returned error", "err", err)
		}
		// Drain any buffered live messages before signaling done.
		select {
		case doneSink <- engineDoneMsg{Result: res, Err: err}:
		default:
		}
	}()
	return tea.Batch(
		listenLive(m.eng),
		listenAnomalies(m.eng),
		listenDone(m.eng),
	)
}

// doneSink is package-level to bridge goroutine to listenDone.
var doneSink = make(chan engineDoneMsg, 1)

func listenLive(e *engine.Engine) tea.Cmd {
	return func() tea.Msg {
		s, ok := <-e.Live()
		if !ok {
			return nil
		}
		return liveTickMsg{Snap: s}
	}
}
func listenAnomalies(e *engine.Engine) tea.Cmd {
	return func() tea.Msg {
		a, ok := <-e.Anomalies()
		if !ok {
			return nil
		}
		return anomalyTickMsg{Event: a}
	}
}
func listenDone(e *engine.Engine) tea.Cmd {
	return func() tea.Msg {
		<-e.Done()
		// Wait briefly to receive final-result handoff.
		select {
		case d := <-doneSink:
			return d
		case <-time.After(2 * time.Second):
			return engineDoneMsg{}
		}
	}
}

// Update implements tea.Model.
func (m *DashboardModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.progress.Width = msg.Width - 20
		if m.progress.Width < 20 {
			m.progress.Width = 20
		}
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			if m.cancel != nil {
				m.cancel()
			}
			m.eng.Stop()
			return m, tea.Quit
		case "esc", "backspace":
			// Stop the test and return to setup.
			if m.cancel != nil {
				m.cancel()
			}
			m.eng.Stop()
			return m, func() tea.Msg { return OpenSetupMsg{} }
		case "h":
			m.hideCharts = !m.hideCharts
		case "p":
			m.eng.Stop()
		}
	case liveTickMsg:
		m.snap = msg.Snap
		m.rps = append(m.rps, msg.Snap.RPS)
		m.p99 = append(m.p99, msg.Snap.P99)
		if len(m.rps) > 120 {
			m.rps = m.rps[len(m.rps)-120:]
		}
		if len(m.p99) > 120 {
			m.p99 = m.p99[len(m.p99)-120:]
		}
		return m, listenLive(m.eng)
	case anomalyTickMsg:
		m.anomalies = append([]engine.Anomaly{msg.Event.Anomaly}, m.anomalies...)
		if len(m.anomalies) > 8 {
			m.anomalies = m.anomalies[:8]
		}
		return m, listenAnomalies(m.eng)
	case engineDoneMsg:
		m.finished = true
		m.finalResult = msg.Result
		m.error = msg.Err
		if msg.Result == nil {
			return m, tea.Quit
		}
		return m, func() tea.Msg { return TestFinishedMsg{Result: msg.Result} }
	}
	return m, nil
}

// View implements tea.Model.
func (m *DashboardModel) View() string {
	w := m.width
	if w <= 0 {
		w = 120
	}
	elapsed := time.Since(m.startedAt)
	remaining := m.cfg.Duration - elapsed
	if remaining < 0 {
		remaining = 0
	}
	pct := 0.0
	if m.cfg.Duration > 0 {
		pct = float64(elapsed) / float64(m.cfg.Duration)
	}
	if pct > 1 {
		pct = 1
	}

	header := lipgloss.JoinHorizontal(lipgloss.Top,
		HeaderStyle.Render("FluxProbe ▸ "+m.cfg.Name),
		"   ",
		LabelStyle.Render("mode: ")+modeBadge(m.cfg.Mode),
		"   ",
		LabelStyle.Render("elapsed: ")+ValueStyle.Render(fmt.Sprintf("%ds", int(elapsed.Seconds()))),
		"   ",
		LabelStyle.Render("remaining: ")+ValueStyle.Render(fmt.Sprintf("%ds", int(remaining.Seconds()))),
	)
	sloBadge := BadgePassStyle.Render(" SLO PASSING ")
	if !m.snap.SLOPassing && m.snap.SLOReason != "" {
		sloBadge = BadgeFailStyle.Render(" SLO BREACH ") + " " + ErrorStyle.Render(m.snap.SLOReason)
	}

	progressBar := m.progress.ViewAs(pct)

	// Charts panel.
	leftWidth := w*60/100 - 4
	rightWidth := w - leftWidth - 6
	if leftWidth < 30 {
		leftWidth = 30
	}
	if rightWidth < 25 {
		rightWidth = 25
	}

	var leftPanel string
	if !m.hideCharts {
		rpsChart := renderChart("Requests / second", m.rps, leftWidth-4, 7, ColorCyan)
		p99Chart := renderChart("p99 latency (ms)", m.p99, leftWidth-4, 7, ColorMagenta)
		leftPanel = PanelStyle.Width(leftWidth).Render(rpsChart + "\n\n" + p99Chart)
	} else {
		leftPanel = PanelStyle.Width(leftWidth).Render(DimStyle.Render("Charts hidden — press H to toggle."))
	}

	// Stats panel.
	stats := m.renderStats()
	rightPanel := PanelStyle.Width(rightWidth).Render(stats)

	body := lipgloss.JoinHorizontal(lipgloss.Top, leftPanel, "  ", rightPanel)

	// Anomalies + recent errors row
	anomBlock := m.renderAnomalies(w)

	help := HelpStyle.Render("Q: quit · P: stop early · H: toggle charts")

	return strings.Join([]string{
		header,
		sloBadge,
		progressBar,
		"",
		body,
		"",
		anomBlock,
		"",
		help,
	}, "\n")
}

func (m *DashboardModel) renderStats() string {
	stat := func(label, value string, style lipgloss.Style) string {
		return LabelStyle.Render(fmt.Sprintf("%-14s", label)) + style.Render(value)
	}
	p99Style := GoodStyle
	if m.cfg.SLO.MaxP99Ms > 0 {
		switch {
		case m.snap.P99 > m.cfg.SLO.MaxP99Ms:
			p99Style = ErrorStyle
		case m.snap.P99 > 0.8*m.cfg.SLO.MaxP99Ms:
			p99Style = WarnStyle
		}
	}
	errStyle := GoodStyle
	if m.snap.ErrorRate > 1 {
		errStyle = ErrorStyle
	} else if m.snap.ErrorRate > 0.1 {
		errStyle = WarnStyle
	}
	lines := []string{
		HeaderStyle.Render("Live stats"),
		"",
		stat("Total", fmt.Sprintf("%d", m.snap.TotalReqs), ValueStyle),
		stat("Successful", fmt.Sprintf("%d", m.snap.OkReqs), GoodStyle),
		stat("Failed", fmt.Sprintf("%d", m.snap.FailReqs), errStyle),
		stat("RPS", fmt.Sprintf("%.0f", m.snap.RPS), ValueStyle),
		stat("Workers", fmt.Sprintf("%d", m.snap.ActiveWorkers), ValueStyle),
		"",
		stat("p50", fmt.Sprintf("%.0fms", m.snap.P50), ValueStyle),
		stat("p95", fmt.Sprintf("%.0fms", m.snap.P95), ValueStyle),
		stat("p99", fmt.Sprintf("%.0fms", m.snap.P99), p99Style),
		stat("Errors", fmt.Sprintf("%.2f%%", m.snap.ErrorRate), errStyle),
		stat("Data in", humanBytes(m.snap.BytesIn), ValueStyle),
	}
	return strings.Join(lines, "\n")
}

func (m *DashboardModel) renderAnomalies(w int) string {
	var sb strings.Builder
	sb.WriteString(SectionTitleStyle.Render("Anomalies & errors") + "\n")
	if len(m.anomalies) == 0 {
		sb.WriteString(DimStyle.Render("No anomalies detected.") + "\n")
	} else {
		for _, a := range m.anomalies {
			sb.WriteString(WarnStyle.Render("⚠ ") +
				DimStyle.Render(fmt.Sprintf("t=%ds  ", int(a.At.Seconds()))) +
				ValueStyle.Render(a.Message) + "\n")
		}
	}
	if len(m.snap.RecentErrors) > 0 {
		sb.WriteString("\n" + LabelStyle.Render("Last errors: "))
		sb.WriteString(ErrorStyle.Render(strings.Join(m.snap.RecentErrors, " · ")))
	}
	return PanelStyle.Width(w - 2).Render(sb.String())
}

func renderChart(title string, data []float64, width, height int, color string) string {
	titleR := lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Bold(true).Render(title)
	if len(data) < 2 {
		return titleR + "\n" + DimStyle.Render("warming up…")
	}
	if width < 20 {
		width = 20
	}
	graph := asciigraph.Plot(data,
		asciigraph.Width(width),
		asciigraph.Height(height),
		asciigraph.Caption(""),
	)
	return titleR + "\n" + lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render(graph)
}

func humanBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	}
	if n < 1024*1024*1024 {
		return fmt.Sprintf("%.1f MiB", float64(n)/(1024*1024))
	}
	return fmt.Sprintf("%.2f GiB", float64(n)/(1024*1024*1024))
}
