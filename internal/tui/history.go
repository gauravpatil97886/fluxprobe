package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gauravpatil97886/fluxprobe/internal/logging"
	"github.com/gauravpatil97886/fluxprobe/internal/store"
)

// HistoryModel is the saved-runs browser.
type HistoryModel struct {
	db        *store.DB
	tbl       table.Model
	rows      []store.RunSummary
	statusMsg string
	loadErr   error
	width     int
	height    int
	selected  []string // ids selected for compare
}

// NewHistoryModel constructs the history browser.
func NewHistoryModel(db *store.DB) *HistoryModel {
	cols := []table.Column{
		{Title: "ID", Width: 8},
		{Title: "Date", Width: 16},
		{Title: "URL", Width: 40},
		{Title: "Mode", Width: 8},
		{Title: "RPS", Width: 8},
		{Title: "p99", Width: 9},
		{Title: "Errors", Width: 8},
		{Title: "SLO", Width: 6},
	}
	t := table.New(
		table.WithColumns(cols),
		table.WithFocused(true),
		table.WithHeight(20),
	)
	st := table.DefaultStyles()
	st.Header = st.Header.Foreground(lipgloss.Color(ColorCyan)).Bold(true)
	st.Selected = st.Selected.Background(lipgloss.Color("#3A3A52")).Foreground(lipgloss.Color(ColorWhite))
	t.SetStyles(st)
	m := &HistoryModel{db: db, tbl: t}
	m.refresh()
	return m
}

func (m *HistoryModel) refresh() {
	rows, err := m.db.ListRuns(context.Background(), 200)
	if err != nil {
		m.loadErr = err
		logging.L().Error("list runs failed", "err", err)
		return
	}
	m.rows = rows
	rs := []table.Row{}
	for _, r := range rows {
		slo := GoodStyle.Render("pass")
		if !r.SLOPassed {
			slo = ErrorStyle.Render("fail")
		}
		rs = append(rs, table.Row{
			r.ID[:8],
			r.StartedAt.Format("01-02 15:04"),
			truncate(r.URL, 38),
			r.Mode,
			fmt.Sprintf("%.0f", r.RPS),
			fmt.Sprintf("%.0fms", r.P99Ms),
			fmt.Sprintf("%.2f%%", r.ErrorRate),
			slo,
		})
	}
	m.tbl.SetRows(rs)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 3 {
		return s[:n]
	}
	return s[:n-1] + "…"
}

// Init implements tea.Model.
func (m *HistoryModel) Init() tea.Cmd { return nil }

// Update implements tea.Model.
func (m *HistoryModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.tbl.SetHeight(msg.Height - 8)
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "b", "esc", "backspace":
			return m, func() tea.Msg { return OpenSetupMsg{} }
		case "enter":
			id := m.currentID()
			if id == "" {
				return m, nil
			}
			return m, func() tea.Msg { return OpenReportMsg{ID: id} }
		case "d":
			id := m.currentID()
			if id == "" {
				return m, nil
			}
			if err := m.db.DeleteRun(context.Background(), id); err != nil {
				m.statusMsg = "✗ delete failed: " + err.Error()
			} else {
				m.statusMsg = "✓ deleted " + id[:8]
				m.refresh()
			}
			return m, nil
		case " ", "x":
			id := m.currentID()
			if id == "" {
				return m, nil
			}
			m.toggleSelected(id)
			return m, nil
		case "c":
			if len(m.selected) != 2 {
				m.statusMsg = "✗ select exactly 2 runs (space) to compare"
				return m, nil
			}
			return m, func() tea.Msg { return OpenCompareMsg{A: m.selected[0], B: m.selected[1]} }
		}
	}
	var cmd tea.Cmd
	m.tbl, cmd = m.tbl.Update(msg)
	return m, cmd
}

func (m *HistoryModel) currentID() string {
	row := m.tbl.SelectedRow()
	if len(row) == 0 {
		return ""
	}
	short := row[0]
	for _, r := range m.rows {
		if strings.HasPrefix(r.ID, short) {
			return r.ID
		}
	}
	return ""
}

func (m *HistoryModel) toggleSelected(id string) {
	for i, s := range m.selected {
		if s == id {
			m.selected = append(m.selected[:i], m.selected[i+1:]...)
			m.statusMsg = fmt.Sprintf("%d selected", len(m.selected))
			return
		}
	}
	if len(m.selected) >= 2 {
		m.selected = m.selected[1:]
	}
	m.selected = append(m.selected, id)
	m.statusMsg = fmt.Sprintf("%d selected", len(m.selected))
}

// View implements tea.Model.
func (m *HistoryModel) View() string {
	if m.loadErr != nil {
		return ErrorStyle.Render("✗ failed to load runs: "+m.loadErr.Error()) + "\n" +
			HelpStyle.Render("press q to quit")
	}
	header := HeaderStyle.Render("FluxProbe ▸ History") + DimStyle.Render(fmt.Sprintf("  (%d runs)", len(m.rows)))
	help := HelpStyle.Render("Enter: open · D: delete · Space: select · C: compare · B: back · Q: quit")
	if m.statusMsg != "" {
		help = lipgloss.JoinHorizontal(lipgloss.Top, HelpStyle.Render(m.statusMsg), "    ", help)
	}
	return strings.Join([]string{header, "", m.tbl.View(), "", help}, "\n")
}
