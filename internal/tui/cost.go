package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gauravpatil97886/fluxprobe/internal/cost"
	"github.com/gauravpatil97886/fluxprobe/internal/engine"
	"github.com/gauravpatil97886/fluxprobe/internal/export"
	"github.com/gauravpatil97886/fluxprobe/internal/logging"
)

// CostModel is the cost-projection screen.
type CostModel struct {
	result *engine.Result

	cfg      cost.InfraConfig
	proj     cost.CostProjectionResult
	vp       viewport.Model
	statusMsg string
	width, height int

	// editable config — index of currently focused field.
	focusIdx  int
	fieldList []costField
}

type costField struct {
	label  string
	values []string
	get    func(c *cost.InfraConfig) string
	set    func(c *cost.InfraConfig, v string)
}

// NewCostModel builds the cost screen.
func NewCostModel(r *engine.Result) *CostModel {
	m := &CostModel{
		result: r,
		cfg:    cost.DefaultInfra(),
		vp:     viewport.New(80, 20),
	}
	m.fieldList = m.buildFields()
	m.recalculate()
	return m
}

func (m *CostModel) buildFields() []costField {
	awsCompute := sortedKeys(cost.AWSEC2Pricing)
	gcpCompute := sortedKeys(cost.GCPComputePricing)
	azCompute := sortedKeys(cost.AzureComputePricing)
	awsDB := sortedKeys(cost.AWSRDSPricing)
	awsCache := sortedKeys(cost.AWSElastiCachePricing)

	return []costField{
		{
			label:  "Provider",
			values: []string{"aws", "gcp", "azure"},
			get:    func(c *cost.InfraConfig) string { return string(c.Provider) },
			set:    func(c *cost.InfraConfig, v string) { c.Provider = cost.CloudProvider(v) },
		},
		{
			label:  "Compute tier",
			values: []string{}, // dynamic — populated based on provider in cycle()
			get:    func(c *cost.InfraConfig) string { return c.ComputeTier },
			set:    func(c *cost.InfraConfig, v string) { c.ComputeTier = v },
		},
		{
			label:  "Compute count",
			values: []string{"1", "2", "3", "4", "5", "6", "8", "10", "12", "16"},
			get:    func(c *cost.InfraConfig) string { return fmt.Sprintf("%d", c.ComputeCount) },
			set: func(c *cost.InfraConfig, v string) {
				var n int
				fmt.Sscanf(v, "%d", &n)
				if n > 0 {
					c.ComputeCount = n
				}
			},
		},
		{
			label:  "Database tier",
			values: append([]string{"none"}, awsDB...),
			get: func(c *cost.InfraConfig) string {
				if c.DatabaseTier == "" {
					return "none"
				}
				return c.DatabaseTier
			},
			set: func(c *cost.InfraConfig, v string) {
				if v == "none" {
					c.DatabaseTier = ""
				} else {
					c.DatabaseTier = v
				}
			},
		},
		{
			label:  "Database storage GB",
			values: []string{"20", "50", "100", "200", "500", "1000"},
			get:    func(c *cost.InfraConfig) string { return fmt.Sprintf("%d", c.DatabaseStorage) },
			set: func(c *cost.InfraConfig, v string) {
				var n int
				fmt.Sscanf(v, "%d", &n)
				c.DatabaseStorage = n
			},
		},
		{
			label:  "Load balancer",
			values: []string{"alb", "nlb", "none"},
			get:    func(c *cost.InfraConfig) string { return c.LoadBalancer },
			set:    func(c *cost.InfraConfig, v string) { c.LoadBalancer = v },
		},
		{
			label:  "CDN",
			values: []string{"no", "yes"},
			get: func(c *cost.InfraConfig) string {
				if c.CDNEnabled {
					return "yes"
				}
				return "no"
			},
			set: func(c *cost.InfraConfig, v string) { c.CDNEnabled = v == "yes" },
		},
		{
			label:  "Cache",
			values: []string{"no", "yes"},
			get: func(c *cost.InfraConfig) string {
				if c.CacheEnabled {
					return "yes"
				}
				return "no"
			},
			set: func(c *cost.InfraConfig, v string) { c.CacheEnabled = v == "yes" },
		},
		{
			label:  "Cache tier",
			values: awsCache,
			get:    func(c *cost.InfraConfig) string { return c.CacheTier },
			set:    func(c *cost.InfraConfig, v string) { c.CacheTier = v },
		},
		// hint-only entries: keep awsCompute/gcpCompute/azCompute referenced
		{
			label:  "_compute_aws",
			values: awsCompute,
		},
		{
			label:  "_compute_gcp",
			values: gcpCompute,
		},
		{
			label:  "_compute_azure",
			values: azCompute,
		},
	}
}

func sortedKeys(m map[string]float64) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (m *CostModel) computeChoices() []string {
	for _, f := range m.fieldList {
		switch m.cfg.Provider {
		case cost.AWS:
			if f.label == "_compute_aws" {
				return f.values
			}
		case cost.GCP:
			if f.label == "_compute_gcp" {
				return f.values
			}
		case cost.Azure:
			if f.label == "_compute_azure" {
				return f.values
			}
		}
	}
	return nil
}

func (m *CostModel) cycleField(dir int) {
	visible := m.visibleFields()
	if len(visible) == 0 {
		return
	}
	i := visible[m.focusIdx]
	field := &m.fieldList[i]
	values := field.values
	if field.label == "Compute tier" {
		values = m.computeChoices()
	}
	if len(values) == 0 {
		return
	}
	cur := field.get(&m.cfg)
	idx := 0
	for j, v := range values {
		if v == cur {
			idx = j
			break
		}
	}
	idx = (idx + dir + len(values)) % len(values)
	field.set(&m.cfg, values[idx])
	// On provider change, ensure compute tier is valid.
	if field.label == "Provider" {
		choices := m.computeChoices()
		ok := false
		for _, c := range choices {
			if c == m.cfg.ComputeTier {
				ok = true
				break
			}
		}
		if !ok && len(choices) > 0 {
			m.cfg.ComputeTier = choices[0]
		}
	}
	m.recalculate()
}

func (m *CostModel) visibleFields() []int {
	out := []int{}
	for i, f := range m.fieldList {
		if strings.HasPrefix(f.label, "_") {
			continue
		}
		out = append(out, i)
	}
	return out
}

func (m *CostModel) recalculate() {
	if m.result == nil {
		return
	}
	metrics := cost.MetricsFromResult(m.result)
	m.proj = cost.Project(metrics, m.cfg)
	m.vp.SetContent(m.body())
	logging.L().Debug("cost recalculated",
		"provider", m.cfg.Provider,
		"tier", m.cfg.ComputeTier,
		"count", m.cfg.ComputeCount,
		"monthly_usd", m.proj.Current.TotalMonthly,
	)
}

// Init implements tea.Model.
func (m *CostModel) Init() tea.Cmd {
	m.vp.SetContent(m.body())
	return nil
}

// Update implements tea.Model.
func (m *CostModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.vp.Width = msg.Width - 4
		m.vp.Height = msg.Height - 6
		m.vp.SetContent(m.body())
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "esc", "backspace":
			return m, func() tea.Msg { return OpenSetupMsg{} }
		case "tab":
			vis := m.visibleFields()
			if len(vis) > 0 {
				m.focusIdx = (m.focusIdx + 1) % len(vis)
			}
			m.vp.SetContent(m.body())
		case "shift+tab":
			vis := m.visibleFields()
			if len(vis) > 0 {
				m.focusIdx = (m.focusIdx - 1 + len(vis)) % len(vis)
			}
			m.vp.SetContent(m.body())
		case "right", "l", "enter":
			m.cycleField(1)
		case "left", "h":
			m.cycleField(-1)
		case "r":
			m.recalculate()
		case "e":
			return m, m.exportCmd()
		case "b":
			return m, func() tea.Msg { return OpenSetupMsg{} }
		}
	}
	var cmd tea.Cmd
	m.vp, cmd = m.vp.Update(msg)
	return m, cmd
}

func (m *CostModel) exportCmd() tea.Cmd {
	return func() tea.Msg {
		path, err := export.WriteHTMLReport(m.result, &m.proj)
		if err != nil {
			m.statusMsg = "✗ export failed: " + err.Error()
			logging.L().Error("html export failed", "err", err)
			return nil
		}
		m.statusMsg = "✓ exported: " + path
		return nil
	}
}

// View implements tea.Model.
func (m *CostModel) View() string {
	header := HeaderStyle.Render("💰 FluxProbe ▸ Cost Projection")
	help := HelpStyle.Render("Tab: next field · ←/→: change · R: recalc · E: export HTML · B/Q: back")
	if m.statusMsg != "" {
		help = lipgloss.JoinHorizontal(lipgloss.Top, HelpStyle.Render(m.statusMsg), "   ", help)
	}
	return strings.Join([]string{header, "", m.vp.View(), "", help}, "\n")
}

func (m *CostModel) body() string {
	r := m.proj
	var sb strings.Builder

	// Infra config block
	sb.WriteString(SectionTitleStyle.Render("Infra config") + "\n")
	visible := m.visibleFields()
	for i, fi := range visible {
		f := m.fieldList[fi]
		val := f.get(&m.cfg)
		styled := ValueStyle.Render(val)
		if i == m.focusIdx {
			styled = InputFocusedStyle.Render("◀ " + val + " ▶")
		}
		sb.WriteString(fmt.Sprintf("  %-20s %s\n", LabelStyle.Render(f.label), styled))
	}
	sb.WriteString("\n")

	// Traffic projection
	sb.WriteString(SectionTitleStyle.Render("Traffic projection") + "\n")
	sb.WriteString(fmt.Sprintf("  %s %.0f RPS avg · %.1f KB avg response · %.2f%% errors\n",
		LabelStyle.Render("From test:"),
		r.Metrics.AvgRPS, r.Metrics.AvgResponseSizeKB, r.Metrics.ErrorRate))
	sb.WriteString(fmt.Sprintf("  %s %s requests · %.1f GB outbound\n",
		LabelStyle.Render("Daily:    "),
		humanInt(r.Projection.DailyRequests), r.Projection.DailyDataGB))
	sb.WriteString(fmt.Sprintf("  %s %s requests · %.1f GB outbound\n\n",
		LabelStyle.Render("Monthly:  "),
		humanInt(r.Projection.MonthlyRequests), r.Projection.MonthlyDataGB))

	// Cost breakdown table
	sb.WriteString(SectionTitleStyle.Render("Cost breakdown") + "\n")
	sb.WriteString(costTable(r) + "\n")

	// Bar chart
	sb.WriteString(SectionTitleStyle.Render("Where the money goes (current load)") + "\n")
	sb.WriteString(barChart(r.Current) + "\n")

	// Optimizations
	sb.WriteString(SectionTitleStyle.Render("Optimizations") + "\n")
	if len(r.Optimizations) == 0 {
		sb.WriteString(GoodStyle.Render("  No major savings opportunities flagged.") + "\n\n")
	} else {
		total := 0.0
		for _, o := range r.Optimizations {
			total += o.MonthlySaving
			sb.WriteString(fmt.Sprintf("  %s %s   %s   %s\n",
				WarnStyle.Render("💡"),
				HeaderStyle.Render(o.Title),
				GoodStyle.Render("Save "+cost.MoneyPerMo(o.MonthlySaving)),
				effortBadge(o.Effort),
			))
			sb.WriteString("     " + DimStyle.Render(o.Description) + "\n\n")
		}
		sb.WriteString(GoodStyle.Render(fmt.Sprintf("  Total potential savings: %s (%s/yr)\n",
			cost.MoneyPerMo(total), cost.Money(total*12))))
		sb.WriteString("\n")
	}

	// Warnings
	if len(r.Warnings) > 0 {
		sb.WriteString(SectionTitleStyle.Render("Warnings") + "\n")
		for _, w := range r.Warnings {
			sb.WriteString("  " + WarnStyle.Render("⚠ ") + ValueStyle.Render(w) + "\n")
		}
	}
	return sb.String()
}

func costTable(r cost.CostProjectionResult) string {
	col := func(label string, vals ...float64) string {
		s := fmt.Sprintf("  %-20s", LabelStyle.Render(label))
		for _, v := range vals {
			s += fmt.Sprintf("%-14s", ValueStyle.Render(cost.MoneyPerMo(v)))
		}
		return s
	}
	headerRow := fmt.Sprintf("  %-20s%-14s%-14s%-14s%-14s", "",
		HeaderStyle.Render("Current"),
		HeaderStyle.Render("2× traffic"),
		HeaderStyle.Render("5× traffic"),
		HeaderStyle.Render("10× traffic"))
	sep := "  " + DimStyle.Render(strings.Repeat("─", 76))
	totalStyle := totalColor(r.Current.TotalMonthly)
	totalRow := fmt.Sprintf("  %-20s%-14s%-14s%-14s%-14s",
		HeaderStyle.Render("TOTAL"),
		totalStyle.Render(cost.MoneyPerMo(r.Current.TotalMonthly)),
		totalColor(r.TwoX.TotalMonthly).Render(cost.MoneyPerMo(r.TwoX.TotalMonthly)),
		totalColor(r.FiveX.TotalMonthly).Render(cost.MoneyPerMo(r.FiveX.TotalMonthly)),
		totalColor(r.TenX.TotalMonthly).Render(cost.MoneyPerMo(r.TenX.TotalMonthly)))
	yearRow := fmt.Sprintf("  %-20s%-14s%-14s%-14s%-14s",
		LabelStyle.Render("Yearly"),
		ValueStyle.Render(cost.Money(r.Current.TotalYearly)),
		ValueStyle.Render(cost.Money(r.TwoX.TotalYearly)),
		ValueStyle.Render(cost.Money(r.FiveX.TotalYearly)),
		ValueStyle.Render(cost.Money(r.TenX.TotalYearly)))
	perM := fmt.Sprintf("  %-20s%-14s%-14s%-14s%-14s",
		LabelStyle.Render("Per million reqs"),
		ValueStyle.Render(cost.Money(r.Current.CostPerMillionReqs)),
		ValueStyle.Render(cost.Money(r.TwoX.CostPerMillionReqs)),
		ValueStyle.Render(cost.Money(r.FiveX.CostPerMillionReqs)),
		ValueStyle.Render(cost.Money(r.TenX.CostPerMillionReqs)))

	rows := []string{
		headerRow, sep,
		col("Compute", r.Current.ComputeMonthly, r.TwoX.ComputeMonthly, r.FiveX.ComputeMonthly, r.TenX.ComputeMonthly),
		col("Database", r.Current.DatabaseMonthly, r.TwoX.DatabaseMonthly, r.FiveX.DatabaseMonthly, r.TenX.DatabaseMonthly),
		col("Load Balancer", r.Current.LoadBalancerMonthly, r.TwoX.LoadBalancerMonthly, r.FiveX.LoadBalancerMonthly, r.TenX.LoadBalancerMonthly),
		col("Data Transfer", r.Current.DataTransferMonthly, r.TwoX.DataTransferMonthly, r.FiveX.DataTransferMonthly, r.TenX.DataTransferMonthly),
		col("Cache", r.Current.CacheMonthly, r.TwoX.CacheMonthly, r.FiveX.CacheMonthly, r.TenX.CacheMonthly),
		col("CDN", r.Current.CDNMonthly, r.TwoX.CDNMonthly, r.FiveX.CDNMonthly, r.TenX.CDNMonthly),
		sep, totalRow, perM, yearRow,
	}
	return strings.Join(rows, "\n")
}

func totalColor(monthly float64) lipgloss.Style {
	switch {
	case monthly < 500:
		return GoodStyle
	case monthly < 2000:
		return WarnStyle
	default:
		return ErrorStyle
	}
}

func barChart(b cost.CostBreakdown) string {
	type row struct {
		name string
		val  float64
	}
	rows := []row{
		{"Data Transfer", b.DataTransferMonthly},
		{"Database", b.DatabaseMonthly},
		{"Compute", b.ComputeMonthly},
		{"Load Balancer", b.LoadBalancerMonthly},
		{"Cache", b.CacheMonthly},
		{"CDN", b.CDNMonthly},
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].val > rows[j].val })
	if b.TotalMonthly == 0 {
		return DimStyle.Render("  no traffic — projection is zero")
	}
	const maxBar = 36
	var sb strings.Builder
	for _, r := range rows {
		if r.val <= 0 {
			continue
		}
		pctV := r.val / b.TotalMonthly * 100
		blocks := int(r.val / b.TotalMonthly * maxBar)
		if blocks < 1 {
			blocks = 1
		}
		bar := lipgloss.NewStyle().Foreground(lipgloss.Color(ColorCyan)).Render(strings.Repeat("█", blocks))
		sb.WriteString(fmt.Sprintf("  %-15s %-40s %s  %s\n",
			LabelStyle.Render(r.name),
			bar,
			ValueStyle.Render(cost.MoneyPerMo(r.val)),
			DimStyle.Render(fmt.Sprintf("(%.1f%%)", pctV))))
	}
	return sb.String()
}

func effortBadge(effort string) string {
	switch strings.ToLower(effort) {
	case "low":
		return BadgePassStyle.Render(" LOW ")
	case "medium":
		return BadgeWarnStyle.Render(" MED ")
	case "high":
		return BadgeFailStyle.Render(" HIGH ")
	}
	return ButtonStyle.Render(" ? ")
}

func humanInt(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}
