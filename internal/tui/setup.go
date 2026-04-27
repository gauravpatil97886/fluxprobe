package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gauravpatil97886/fluxprobe/internal/engine"
	"github.com/gauravpatil97886/fluxprobe/internal/logging"
	"github.com/gauravpatil97886/fluxprobe/internal/store"
)

// SetupModel is the curl-paste + config form.
type SetupModel struct {
	db *store.DB

	// inputs
	curlArea textarea.Model
	urlIn    textinput.Model

	conc    textinput.Model
	dur     textinput.Model
	ramp    textinput.Model
	timeout textinput.Model

	maxP99   textinput.Model
	maxErr   textinput.Model
	minTput  textinput.Model

	authTokens textinput.Model
	userMin    textinput.Model
	userMax    textinput.Model
	userHdr    textinput.Model

	jsonFields textinput.Model

	profileName textinput.Model

	// state
	mode      engine.Mode
	connMode  engine.ConnMode
	parsed    *engine.Request
	varianceOn bool
	userIDInBody bool

	focusOrder []*textinput.Model
	fieldNames []string // parallel to focusOrder, used for help lookup
	focusIdx   int
	areaFocus  bool

	// click hot-zones (Y-line in last rendered View)
	zoneModeY     int
	zoneConnY     int
	zoneVarianceY int
	zoneStartY    int
	zoneSaveY     int

	parseErr string
	statusMsg string
	width    int
	height   int
}

// fieldHints provides developer-friendly explanations shown under each field
// and in the contextual help panel.
var fieldHints = map[string]string{
	"url":        "Full request URL. Auto-filled when you paste a curl. Example: https://api.example.com/v1/users",
	"conc":       "Number of parallel workers sending requests at once. Start with 10–50 for an API; 1–5 for a slow backend.",
	"dur":        "Total test length in seconds. 15–30s is enough for smoke tests; 300s+ for soak tests.",
	"ramp":       "Seconds to gradually grow from 1 worker to full concurrency. Use 3–10s to avoid thundering-herd at start.",
	"timeout":    "Per-request timeout in ms. Treat anything beyond this as a failure. Common: 5000 (5s).",
	"maxP99":     "SLO: maximum acceptable p99 latency in ms. Test FAILS if exceeded. Typical: 200–500ms for APIs.",
	"maxErr":     "SLO: maximum acceptable error percent (5xx + transport). Typical: 0.1–1%.",
	"minTput":    "SLO: minimum required req/s. Set 0 to skip this check.",
	"authTokens": "Comma-separated bearer tokens. The engine rotates them round-robin so you don't single-user-rate-limit.",
	"userMin":    "Lowest synthetic user-id (inclusive).",
	"userMax":    "Highest synthetic user-id (exclusive). 0,0 disables.",
	"userHdr":    "Header name to inject the random user-id into. Example: X-User-Id.",
	"jsonFields": "Comma-separated JSON keys whose value should be replaced with a random integer per request. Helps avoid response-cache hits.",
	"profile":    "Save the current setup under this name. Reuse later via 'fluxprobe run --profile <name>'.",
}

// modeHint explains the currently selected load mode.
func modeHint(m engine.Mode) string {
	switch m {
	case engine.ModeConstant:
		return "CONSTANT — fixed concurrency for the full duration. Best for steady-state benchmarks."
	case engine.ModeSweep:
		return "SWEEP — auto-increases concurrency until SLO breach or >5% errors. Finds your capacity ceiling."
	case engine.ModeSpike:
		return "SPIKE — base load, then 5× spike, then back. Tests recovery from sudden traffic surges."
	case engine.ModeSoak:
		return "SOAK — low fixed concurrency for a long duration. Surfaces memory leaks and slow degradation."
	}
	return ""
}

// connHint explains the connection mode.
func connHint(c engine.ConnMode) string {
	switch c {
	case engine.ConnKeepAlive:
		return "KEEPALIVE — reuse TCP connections (default, what real clients do)."
	case engine.ConnFresh:
		return "FRESH — new connection per request. Includes DNS/TLS overhead in every latency sample."
	case engine.ConnHTTP2:
		return "HTTP2 — multiplexed connections; useful when the server advertises h2."
	}
	return ""
}

// NewSetupModel constructs the setup screen.
func NewSetupModel(db *store.DB, prefill *engine.Config) *SetupModel {
	m := &SetupModel{db: db, mode: engine.ModeConstant, connMode: engine.ConnKeepAlive}

	m.curlArea = textarea.New()
	m.curlArea.Placeholder = "Paste a raw curl command or HTTP request here. Press Tab to parse."
	m.curlArea.SetHeight(6)
	m.curlArea.SetWidth(100)
	m.curlArea.CharLimit = 0
	m.curlArea.Focus()
	m.areaFocus = true

	m.urlIn = mkInput("https://api.example.com/v1/endpoint", "URL", 80)

	m.conc = mkInput("10", "Concurrency", 8)
	m.dur = mkInput("30", "Duration (s)", 8)
	m.ramp = mkInput("0", "Ramp-up (s)", 8)
	m.timeout = mkInput("5000", "Timeout (ms)", 8)

	m.maxP99 = mkInput("500", "p99 (ms)", 8)
	m.maxErr = mkInput("1", "Errors (%)", 8)
	m.minTput = mkInput("0", "Min RPS", 8)

	m.authTokens = mkInput("", "Comma-separated tokens", 60)
	m.userMin = mkInput("0", "Min user id", 10)
	m.userMax = mkInput("0", "Max user id", 10)
	m.userHdr = mkInput("X-User-Id", "User-id header", 24)

	m.jsonFields = mkInput("", "Comma-separated field names", 40)

	m.profileName = mkInput("", "Profile name (optional)", 24)

	m.focusOrder = []*textinput.Model{
		&m.urlIn,
		&m.conc, &m.dur, &m.ramp, &m.timeout,
		&m.maxP99, &m.maxErr, &m.minTput,
		&m.authTokens, &m.userMin, &m.userMax, &m.userHdr,
		&m.jsonFields,
		&m.profileName,
	}
	m.fieldNames = []string{
		"url",
		"conc", "dur", "ramp", "timeout",
		"maxP99", "maxErr", "minTput",
		"authTokens", "userMin", "userMax", "userHdr",
		"jsonFields",
		"profile",
	}
	m.focusIdx = -1 // textarea has focus

	if prefill != nil {
		m.applyPrefill(prefill)
	}
	return m
}

func mkInput(placeholder, prompt string, width int) textinput.Model {
	t := textinput.New()
	t.Placeholder = placeholder
	t.Prompt = ""
	t.CharLimit = 4096
	t.Width = width
	return t
}

func (m *SetupModel) applyPrefill(cfg *engine.Config) {
	if cfg.Request != nil {
		m.parsed = cfg.Request
		m.urlIn.SetValue(cfg.Request.URL)
		// Reconstruct a curl-ish preview for the textarea.
		var sb strings.Builder
		sb.WriteString("curl -X ")
		sb.WriteString(cfg.Request.Method)
		sb.WriteString(" \\\n  ")
		for k, v := range cfg.Request.Headers {
			sb.WriteString(fmt.Sprintf("-H %q \\\n  ", k+": "+v))
		}
		if cfg.Request.Body != "" {
			sb.WriteString(fmt.Sprintf("-d %q \\\n  ", cfg.Request.Body))
		}
		sb.WriteString(cfg.Request.URL)
		m.curlArea.SetValue(sb.String())
	}
	if cfg.Concurrency > 0 {
		m.conc.SetValue(strconv.Itoa(cfg.Concurrency))
	}
	if cfg.Duration > 0 {
		m.dur.SetValue(strconv.Itoa(int(cfg.Duration.Seconds())))
	}
	if cfg.RampUp > 0 {
		m.ramp.SetValue(strconv.Itoa(int(cfg.RampUp.Seconds())))
	}
	if cfg.Timeout > 0 {
		m.timeout.SetValue(strconv.Itoa(int(cfg.Timeout.Milliseconds())))
	}
	if cfg.SLO.MaxP99Ms > 0 {
		m.maxP99.SetValue(fmt.Sprintf("%g", cfg.SLO.MaxP99Ms))
	}
	if cfg.SLO.MaxErrorRate > 0 {
		m.maxErr.SetValue(fmt.Sprintf("%g", cfg.SLO.MaxErrorRate))
	}
	if cfg.SLO.MinThroughput > 0 {
		m.minTput.SetValue(fmt.Sprintf("%g", cfg.SLO.MinThroughput))
	}
	if cfg.Mode != "" {
		m.mode = cfg.Mode
	}
	if cfg.ConnMode != "" {
		m.connMode = cfg.ConnMode
	}
	if cfg.Variance.Enabled {
		m.varianceOn = true
		m.authTokens.SetValue(strings.Join(cfg.Variance.AuthTokens, ","))
		m.userMin.SetValue(strconv.Itoa(cfg.Variance.UserIDMin))
		m.userMax.SetValue(strconv.Itoa(cfg.Variance.UserIDMax))
		m.userHdr.SetValue(cfg.Variance.UserIDHeader)
		m.userIDInBody = cfg.Variance.UserIDInBody
		m.jsonFields.SetValue(strings.Join(cfg.Variance.JSONFields, ","))
	}
}

// Init implements tea.Model.
func (m *SetupModel) Init() tea.Cmd { return textinput.Blink }

// Update implements tea.Model.
func (m *SetupModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		w := msg.Width - 4
		if w < 40 {
			w = 40
		}
		m.curlArea.SetWidth(w)

	case tea.MouseMsg:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			switch msg.Y {
			case m.zoneModeY:
				m.cycleMode()
				return m, nil
			case m.zoneConnY:
				m.cycleConnMode()
				return m, nil
			case m.zoneVarianceY:
				m.varianceOn = !m.varianceOn
				return m, nil
			case m.zoneStartY:
				return m, m.startCmd()
			case m.zoneSaveY:
				return m, m.saveProfileCmd()
			}
		}

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "f5", "ctrl+r":
			return m, m.startCmd()
		case "ctrl+h":
			return m, func() tea.Msg { return OpenHistoryMsg{} }
		case "ctrl+s":
			return m, m.saveProfileCmd()
		case "ctrl+m":
			m.cycleMode()
			return m, nil
		case "ctrl+n":
			m.cycleConnMode()
			return m, nil
		case "ctrl+v":
			m.varianceOn = !m.varianceOn
			return m, nil
		case "ctrl+b":
			m.userIDInBody = !m.userIDInBody
			return m, nil
		case "tab":
			if m.areaFocus {
				m.tryParse()
			}
			m.advanceFocus(1)
			return m, nil
		case "shift+tab":
			m.advanceFocus(-1)
			return m, nil
		case "enter":
			if m.areaFocus {
				// pass through to textarea (newline)
				break
			}
			return m, m.startCmd()
		}
	}

	var cmd tea.Cmd
	if m.areaFocus {
		m.curlArea, cmd = m.curlArea.Update(msg)
	} else if m.focusIdx >= 0 && m.focusIdx < len(m.focusOrder) {
		var c tea.Cmd
		*m.focusOrder[m.focusIdx], c = m.focusOrder[m.focusIdx].Update(msg)
		cmd = c
	}
	return m, cmd
}

func (m *SetupModel) advanceFocus(dir int) {
	// Order: textarea(-1) -> 0..len-1 -> textarea
	total := len(m.focusOrder)
	if m.areaFocus {
		m.curlArea.Blur()
		m.areaFocus = false
		if dir > 0 {
			m.focusIdx = 0
		} else {
			m.focusIdx = total - 1
		}
	} else {
		m.focusOrder[m.focusIdx].Blur()
		m.focusIdx += dir
		if m.focusIdx < 0 || m.focusIdx >= total {
			m.areaFocus = true
			m.focusIdx = -1
			m.curlArea.Focus()
			return
		}
	}
	if m.focusIdx >= 0 && m.focusIdx < total {
		m.focusOrder[m.focusIdx].Focus()
	}
}

func (m *SetupModel) cycleMode() {
	switch m.mode {
	case engine.ModeConstant:
		m.mode = engine.ModeSweep
	case engine.ModeSweep:
		m.mode = engine.ModeSpike
	case engine.ModeSpike:
		m.mode = engine.ModeSoak
	default:
		m.mode = engine.ModeConstant
	}
}

func (m *SetupModel) cycleConnMode() {
	switch m.connMode {
	case engine.ConnKeepAlive:
		m.connMode = engine.ConnFresh
	case engine.ConnFresh:
		m.connMode = engine.ConnHTTP2
	default:
		m.connMode = engine.ConnKeepAlive
	}
}

func (m *SetupModel) tryParse() {
	raw := strings.TrimSpace(m.curlArea.Value())
	if raw == "" {
		m.parseErr = ""
		return
	}
	req, err := engine.ParseAny(raw)
	if err != nil {
		m.parseErr = err.Error()
		logging.L().Warn("curl parse failed", "err", err)
		return
	}
	m.parsed = req
	m.urlIn.SetValue(req.URL)
	m.parseErr = ""
	logging.L().Info("curl parsed", "method", req.Method, "url", req.URL, "headers", len(req.Headers))
}

func (m *SetupModel) buildConfig() (engine.Config, error) {
	req := m.parsed
	if req == nil {
		// Build from URL field.
		url := strings.TrimSpace(m.urlIn.Value())
		if url == "" {
			return engine.Config{}, fmt.Errorf("URL is required (paste a curl or fill the URL field)")
		}
		req = &engine.Request{Method: "GET", URL: url, Headers: map[string]string{}}
	} else {
		// Allow the user to override URL.
		if u := strings.TrimSpace(m.urlIn.Value()); u != "" {
			req.URL = u
		}
	}

	conc, err := atoiDef(m.conc.Value(), 10)
	if err != nil {
		return engine.Config{}, fmt.Errorf("concurrency: %w", err)
	}
	dur, err := atoiDef(m.dur.Value(), 30)
	if err != nil {
		return engine.Config{}, fmt.Errorf("duration: %w", err)
	}
	ramp, err := atoiDef(m.ramp.Value(), 0)
	if err != nil {
		return engine.Config{}, fmt.Errorf("ramp-up: %w", err)
	}
	to, err := atoiDef(m.timeout.Value(), 5000)
	if err != nil {
		return engine.Config{}, fmt.Errorf("timeout: %w", err)
	}
	maxP99, _ := atofDef(m.maxP99.Value(), 0)
	maxErr, _ := atofDef(m.maxErr.Value(), 0)
	minRps, _ := atofDef(m.minTput.Value(), 0)

	cfg := engine.Config{
		Name:        deriveName(req.URL),
		Request:     req,
		Concurrency: conc,
		Duration:    time.Duration(dur) * time.Second,
		RampUp:      time.Duration(ramp) * time.Second,
		Timeout:     time.Duration(to) * time.Millisecond,
		Mode:        m.mode,
		ConnMode:    m.connMode,
		SLO: engine.SLO{
			MaxP99Ms:      maxP99,
			MaxErrorRate:  maxErr,
			MinThroughput: minRps,
		},
	}
	if m.varianceOn {
		userMin, _ := atoiDef(m.userMin.Value(), 0)
		userMax, _ := atoiDef(m.userMax.Value(), 0)
		toks := splitCSV(m.authTokens.Value())
		fields := splitCSV(m.jsonFields.Value())
		cfg.Variance = engine.Variance{
			Enabled:      true,
			AuthTokens:   toks,
			JSONFields:   fields,
			UserIDMin:    userMin,
			UserIDMax:    userMax,
			UserIDHeader: strings.TrimSpace(m.userHdr.Value()),
			UserIDInBody: m.userIDInBody,
		}
	}
	return cfg, nil
}

func (m *SetupModel) startCmd() tea.Cmd {
	return func() tea.Msg {
		cfg, err := m.buildConfig()
		if err != nil {
			m.statusMsg = "✗ " + err.Error()
			logging.L().Warn("invalid setup", "err", err)
			return nil
		}
		logging.L().Info("starting test", "name", cfg.Name, "url", cfg.Request.URL, "mode", cfg.Mode)
		return StartTestMsg{Config: cfg}
	}
}

func (m *SetupModel) saveProfileCmd() tea.Cmd {
	return func() tea.Msg {
		name := strings.TrimSpace(m.profileName.Value())
		if name == "" {
			m.statusMsg = "✗ profile name required (Ctrl+S)"
			return nil
		}
		cfg, err := m.buildConfig()
		if err != nil {
			m.statusMsg = "✗ " + err.Error()
			return nil
		}
		if err := m.db.SaveProfile(context.Background(), name, cfg); err != nil {
			m.statusMsg = "✗ save failed: " + err.Error()
			logging.L().Error("save profile failed", "name", name, "err", err)
			return nil
		}
		m.statusMsg = "✓ profile saved: " + name
		return nil
	}
}

func atoiDef(s string, def int) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return def, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, err
	}
	return n, nil
}
func atofDef(s string, def float64) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return def, nil
	}
	return strconv.ParseFloat(s, 64)
}
func splitCSV(s string) []string {
	out := []string{}
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func deriveName(url string) string {
	u := strings.TrimPrefix(url, "https://")
	u = strings.TrimPrefix(u, "http://")
	if i := strings.Index(u, "?"); i >= 0 {
		u = u[:i]
	}
	if len(u) > 60 {
		u = u[:60]
	}
	return u
}

// View implements tea.Model.
func (m *SetupModel) View() string {
	w := m.width
	if w <= 0 {
		w = 100
	}
	var sb strings.Builder
	lineNo := 0
	writeLine := func(s string) {
		sb.WriteString(s)
		sb.WriteString("\n")
		lineNo += strings.Count(s, "\n") + 1
	}

	// Banner
	banner := GradientLogo()
	sb.WriteString(banner)
	lineNo += strings.Count(banner, "\n")
	writeLine(DimStyle.Render("Terminal load testing — paste a curl, hit Tab, then F5 to launch."))
	writeLine(DimStyle.Render("Created by ") + LabelStyle.Render("Gaurav Patil") + DimStyle.Render(" · MIT licensed.") + "  " +
		HelpStyle.Render("Mouse-click anywhere underlined to toggle/run."))
	writeLine("")

	// Section A — request
	writeLine(SectionTitleStyle.Render("A. Paste a curl command (or raw HTTP request)"))
	writeLine(DimStyle.Render("   Tip: copy from browser DevTools → Network → right-click → Copy as cURL. Press Tab to parse."))
	areaBox := PanelStyle.Width(w - 2).Render(m.curlArea.View())
	sb.WriteString(areaBox)
	sb.WriteString("\n")
	lineNo += strings.Count(areaBox, "\n") + 1
	if m.parseErr != "" {
		writeLine(ErrorStyle.Render("   ✗ parse error: " + m.parseErr))
	}
	if m.parsed != nil {
		writeLine(GoodStyle.Render("   ✓ parsed:") + " " +
			LabelStyle.Render(m.parsed.Method) + " " + ValueStyle.Render(m.parsed.URL) +
			DimStyle.Render(fmt.Sprintf("  (%d headers · body %d bytes)", len(m.parsed.Headers), len(m.parsed.Body))))
	}
	writeLine(LabelStyle.Render("URL ") + DimStyle.Render("(target endpoint)") + LabelStyle.Render(":  ") + inputView(&m.urlIn, m.focused(&m.urlIn)))
	writeLine("")

	// Section B — load
	writeLine(SectionTitleStyle.Render("B. Load profile") + DimStyle.Render("   How hard to push the endpoint"))
	writeLine(LabelStyle.Render("Concurrency (parallel workers):  ") + inputView(&m.conc, m.focused(&m.conc)) +
		DimStyle.Render("   e.g. 10–50 for an API"))
	writeLine(LabelStyle.Render("Duration in seconds:             ") + inputView(&m.dur, m.focused(&m.dur)) +
		DimStyle.Render("   total test length, e.g. 30"))
	writeLine(LabelStyle.Render("Ramp-up in seconds:              ") + inputView(&m.ramp, m.focused(&m.ramp)) +
		DimStyle.Render("   ease workers in, e.g. 5"))
	writeLine(LabelStyle.Render("Per-request timeout in ms:       ") + inputView(&m.timeout, m.focused(&m.timeout)) +
		DimStyle.Render("   anything slower counts as a failure, e.g. 5000"))

	// mode + conn — clickable
	m.zoneModeY = lineNo
	writeLine(LabelStyle.Render("Mode (Ctrl+M / click): ") + modeBadge(m.mode) +
		"  " + DimStyle.Render(modeHint(m.mode)))
	m.zoneConnY = lineNo
	writeLine(LabelStyle.Render("Conn (Ctrl+N / click): ") + connBadge(m.connMode) +
		"  " + DimStyle.Render(connHint(m.connMode)))
	writeLine("")

	// Section C — SLO
	writeLine(SectionTitleStyle.Render("C. Service Level Objectives") + DimStyle.Render("   Test FAILS if any threshold is breached"))
	writeLine(LabelStyle.Render("Max p99 latency (ms):   ") + inputView(&m.maxP99, m.focused(&m.maxP99)) +
		DimStyle.Render("   1% slowest requests must stay below this, e.g. 500"))
	writeLine(LabelStyle.Render("Max error rate (%):     ") + inputView(&m.maxErr, m.focused(&m.maxErr)) +
		DimStyle.Render("   5xx + transport errors / total, e.g. 1"))
	writeLine(LabelStyle.Render("Min throughput (req/s): ") + inputView(&m.minTput, m.focused(&m.minTput)) +
		DimStyle.Render("   leave 0 to skip"))
	writeLine("")

	// Section D — variance
	tag := "OFF"
	tagS := DimStyle
	if m.varianceOn {
		tag = "ON"
		tagS = GoodStyle
	}
	m.zoneVarianceY = lineNo
	writeLine(SectionTitleStyle.Render("D. Request variance (Ctrl+V / click): " + tagS.Render(tag)) +
		DimStyle.Render("   rotates auth + randomizes payloads to bypass response caches"))
	if m.varianceOn {
		writeLine(LabelStyle.Render("Auth tokens (comma-separated):  ") + inputView(&m.authTokens, m.focused(&m.authTokens)) +
			DimStyle.Render("   rotated round-robin per request"))
		writeLine(LabelStyle.Render("User-id min:                    ") + inputView(&m.userMin, m.focused(&m.userMin)) +
			DimStyle.Render("   inclusive lower bound"))
		writeLine(LabelStyle.Render("User-id max:                    ") + inputView(&m.userMax, m.focused(&m.userMax)) +
			DimStyle.Render("   exclusive upper bound; set both to 0 to disable"))
		writeLine(LabelStyle.Render("User-id header name:            ") + inputView(&m.userHdr, m.focused(&m.userHdr)) +
			DimStyle.Render("   e.g. X-User-Id"))
		bodyTag := "off"
		bodyTagS := DimStyle
		if m.userIDInBody {
			bodyTag = "on"
			bodyTagS = GoodStyle
		}
		writeLine(LabelStyle.Render("Replace ${user_id} in body (Ctrl+B): ") + bodyTagS.Render(bodyTag))
		writeLine(LabelStyle.Render("JSON fields to randomize (CSV): ") + inputView(&m.jsonFields, m.focused(&m.jsonFields)) +
			DimStyle.Render("   keys whose value is replaced with a random int"))
	}
	writeLine("")

	// Section E — profile
	writeLine(SectionTitleStyle.Render("E. Save / load profile"))
	writeLine(LabelStyle.Render("Profile name (optional): ") + inputView(&m.profileName, m.focused(&m.profileName)) +
		DimStyle.Render("   reuse later via 'fluxprobe run --profile <name>'"))
	m.zoneSaveY = lineNo
	writeLine(ButtonStyle.Render(" SAVE PROFILE (Ctrl+S) ") + "  " + DimStyle.Render("click to save the form above as a named profile"))
	writeLine("")

	// Big start button
	m.zoneStartY = lineNo
	writeLine(BadgePassStyle.Render("  ▶ START LOAD TEST (F5 / Enter)  ") + "  " +
		DimStyle.Render("click to launch with the values above"))
	writeLine("")

	// Status
	if m.statusMsg != "" {
		style := GoodStyle
		if strings.HasPrefix(m.statusMsg, "✗") {
			style = ErrorStyle
		}
		writeLine(style.Render(m.statusMsg))
	}

	// Contextual help panel — explains the currently focused field
	helpKey := "url"
	if m.areaFocus {
		helpKey = "_area"
	} else if m.focusIdx >= 0 && m.focusIdx < len(m.fieldNames) {
		helpKey = m.fieldNames[m.focusIdx]
	}
	hint := fieldHints[helpKey]
	if helpKey == "_area" {
		hint = "Paste a real curl command here. Supports -X, -H, -d/--data, -u, -b, -F, --compressed, -k. Tab to parse, then Tab again to move to the form."
	}
	if hint != "" {
		writeLine(PanelStyle.Width(w - 2).Render(
			HeaderStyle.Render("ℹ  Field help") + "\n" + ValueStyle.Render(hint)))
	}

	// Bottom keymap
	sb.WriteString(HelpStyle.Render(
		"Tab: next field/parse · Shift+Tab: prev · F5/Enter: start · Ctrl+S: save profile · " +
			"Ctrl+M: cycle mode · Ctrl+N: cycle conn · Ctrl+V: variance · Ctrl+H: history · " +
			"Esc/Backspace: go back · Ctrl+C: quit · Mouse: click badges & buttons, scroll the textarea"))
	return sb.String()
}

func (m *SetupModel) focused(t *textinput.Model) bool {
	if m.areaFocus {
		return false
	}
	if m.focusIdx < 0 || m.focusIdx >= len(m.focusOrder) {
		return false
	}
	return m.focusOrder[m.focusIdx] == t
}

func inputView(t *textinput.Model, focused bool) string {
	v := t.View()
	if focused {
		return InputFocusedStyle.Render(v)
	}
	return InputBlurredStyle.Render(v)
}

func formRow(args ...any) string {
	if len(args)%3 != 0 {
		return ""
	}
	cells := []string{}
	for i := 0; i < len(args); i += 3 {
		label := args[i].(string)
		t := args[i+1].(*textinput.Model)
		focused := args[i+2].(bool)
		cells = append(cells, LabelStyle.Render(label+": ")+inputView(t, focused))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, joinWithSep(cells, "   ")...)
}

func joinWithSep(parts []string, sep string) []string {
	if len(parts) <= 1 {
		return parts
	}
	out := []string{parts[0]}
	for _, p := range parts[1:] {
		out = append(out, sep, p)
	}
	return out
}

func modeBadge(m engine.Mode) string {
	label := strings.ToUpper(string(m))
	switch m {
	case engine.ModeConstant:
		return BadgePassStyle.Render(label)
	case engine.ModeSweep:
		return BadgeWarnStyle.Render(label)
	case engine.ModeSpike:
		return BadgeFailStyle.Render(label)
	default:
		return ButtonStyle.Render(label)
	}
}

func connBadge(c engine.ConnMode) string {
	return ButtonStyle.Render(strings.ToUpper(string(c)))
}
