// Package tui hosts the bubbletea models for FluxProbe.
//
// The top-level App is a state machine across several screens:
// setup -> dashboard -> report, plus history and compare browsers.
package tui

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gauravpatil97886/fluxprobe/internal/engine"
	"github.com/gauravpatil97886/fluxprobe/internal/logging"
	"github.com/gauravpatil97886/fluxprobe/internal/store"
)

type screen int

const (
	screenSetup screen = iota
	screenDashboard
	screenReport
	screenHistory
	screenCompare
	screenCost
)

// App is the root bubbletea model.
type App struct {
	db      *store.DB
	current screen
	width   int
	height  int

	setup     *SetupModel
	dashboard *DashboardModel
	report    *ReportModel
	history   *HistoryModel
	compare   *CompareModel
	costView  *CostModel
	lastResult *engine.Result

	// initial intent — what to land on at startup.
	initial screen
}

// AppOpts configures App at startup.
type AppOpts struct {
	DB         *store.DB
	StartAt    string // "setup" | "history" | "report" | "compare"
	PrefillCfg *engine.Config
	ReportID   string
	CompareA   string
	CompareB   string
}

// NewApp constructs the root model.
func NewApp(opts AppOpts) *App {
	a := &App{db: opts.DB, current: screenSetup, initial: screenSetup}
	a.setup = NewSetupModel(opts.DB, opts.PrefillCfg)

	switch opts.StartAt {
	case "history":
		a.history = NewHistoryModel(opts.DB)
		a.current = screenHistory
		a.initial = screenHistory
	case "report":
		a.report = NewReportModelFromStore(opts.DB, opts.ReportID)
		a.current = screenReport
		a.initial = screenReport
	case "compare":
		a.compare = NewCompareModel(opts.DB, opts.CompareA, opts.CompareB)
		a.current = screenCompare
		a.initial = screenCompare
	}
	return a
}

// Init implements tea.Model.
func (a *App) Init() tea.Cmd {
	switch a.current {
	case screenHistory:
		return a.history.Init()
	case screenReport:
		return a.report.Init()
	case screenCompare:
		return a.compare.Init()
	default:
		return a.setup.Init()
	}
}

// Update implements tea.Model.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = m.Width, m.Height
	case StartTestMsg:
		eng := engine.NewEngine(m.Config)
		a.dashboard = NewDashboardModel(eng, m.Config)
		a.current = screenDashboard
		return a, a.dashboard.Init()
	case TestFinishedMsg:
		logging.L().Info("test finished, switching to report")
		a.lastResult = m.Result
		a.report = NewReportModel(a.db, m.Result)
		a.current = screenReport
		return a, a.report.Init()
	case OpenCostMsg:
		if m.Result != nil {
			a.lastResult = m.Result
		}
		if a.lastResult == nil {
			return a, nil
		}
		a.costView = NewCostModel(a.lastResult)
		a.current = screenCost
		return a, a.costView.Init()
	case OpenHistoryMsg:
		a.history = NewHistoryModel(a.db)
		a.current = screenHistory
		return a, a.history.Init()
	case OpenSetupMsg:
		a.current = screenSetup
		return a, nil
	case OpenReportMsg:
		a.report = NewReportModelFromStore(a.db, m.ID)
		a.current = screenReport
		return a, a.report.Init()
	case OpenCompareMsg:
		a.compare = NewCompareModel(a.db, m.A, m.B)
		a.current = screenCompare
		return a, a.compare.Init()
	}

	var cmd tea.Cmd
	switch a.current {
	case screenSetup:
		_, cmd = a.setup.Update(msg)
	case screenDashboard:
		_, cmd = a.dashboard.Update(msg)
	case screenReport:
		_, cmd = a.report.Update(msg)
	case screenHistory:
		_, cmd = a.history.Update(msg)
	case screenCompare:
		_, cmd = a.compare.Update(msg)
	case screenCost:
		_, cmd = a.costView.Update(msg)
	}
	return a, cmd
}

// View implements tea.Model.
func (a *App) View() string {
	switch a.current {
	case screenSetup:
		return a.setup.View()
	case screenDashboard:
		return a.dashboard.View()
	case screenReport:
		return a.report.View()
	case screenHistory:
		return a.history.View()
	case screenCompare:
		return a.compare.View()
	case screenCost:
		return a.costView.View()
	}
	return ""
}

// Run starts the bubbletea program.
func (a *App) Run(ctx context.Context) error {
	p := tea.NewProgram(a, tea.WithAltScreen(), tea.WithMouseCellMotion())
	go func() {
		<-ctx.Done()
		p.Quit()
	}()
	_, err := p.Run()
	return err
}

// --- inter-screen messages ---

type StartTestMsg struct{ Config engine.Config }
type TestFinishedMsg struct{ Result *engine.Result }
type OpenHistoryMsg struct{}
type OpenSetupMsg struct{}
type OpenReportMsg struct{ ID string }
type OpenCompareMsg struct{ A, B string }
type OpenCostMsg struct{ Result *engine.Result }
