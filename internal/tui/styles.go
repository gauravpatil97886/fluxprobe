package tui

import "github.com/charmbracelet/lipgloss"

const (
	ColorCyan    = "#00D7FF"
	ColorGreen   = "#00FF87"
	ColorYellow  = "#FFD700"
	ColorRed     = "#FF5F5F"
	ColorMagenta = "#FF79C6"
	ColorDim     = "#6272A4"
	ColorWhite   = "#F8F8F2"
	ColorBg      = "#1E1E2E"
	ColorOrange  = "#FFB86C"
	ColorPurple  = "#BD93F9"
)

var (
	HeaderStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color(ColorCyan))

	SectionTitleStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color(ColorCyan)).
				MarginBottom(1)

	LabelStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorMagenta))

	ValueStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorWhite))

	GoodStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorGreen)).
			Bold(true)

	WarnStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorYellow)).
			Bold(true)

	ErrorStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorRed)).
			Bold(true)

	DimStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorDim))

	PanelStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(ColorDim)).
			Padding(0, 1)

	ActivePanelStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(lipgloss.Color(ColorCyan)).
				Padding(0, 1)

	BannerStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorMagenta)).
			Bold(true)

	ButtonStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorBg)).
			Background(lipgloss.Color(ColorCyan)).
			Bold(true).
			Padding(0, 2)

	HelpStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorDim)).
			Italic(true)

	InputFocusedStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color(ColorWhite)).
				Background(lipgloss.Color("#2A2A3E"))

	InputBlurredStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color(ColorDim))

	BadgePassStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorBg)).
			Background(lipgloss.Color(ColorGreen)).
			Bold(true).
			Padding(0, 1)

	BadgeFailStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorWhite)).
			Background(lipgloss.Color(ColorRed)).
			Bold(true).
			Padding(0, 1)

	BadgeWarnStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(ColorBg)).
			Background(lipgloss.Color(ColorYellow)).
			Bold(true).
			Padding(0, 1)
)

const Logo = `███████╗██╗     ██╗   ██╗██╗  ██╗
██╔════╝██║     ██║   ██║╚██╗██╔╝
█████╗  ██║     ██║   ██║ ╚███╔╝
██╔══╝  ██║     ██║   ██║ ██╔██╗
██║     ███████╗╚██████╔╝██╔╝ ██╗
╚═╝     ╚══════╝ ╚═════╝ ╚═╝  ╚═╝
██████╗ ██████╗  ██████╗ ██████╗ ███████╗
██╔══██╗██╔══██╗██╔═══██╗██╔══██╗██╔════╝
██████╔╝██████╔╝██║   ██║██████╔╝█████╗
██╔═══╝ ██╔══██╗██║   ██║██╔══██╗██╔══╝
██║     ██║  ██║╚██████╔╝██████╔╝███████╗
╚═╝     ╚═╝  ╚═╝ ╚═════╝ ╚═════╝ ╚══════╝`

// GradientLogo returns the logo with line-by-line color gradient.
func GradientLogo() string {
	colors := []string{
		ColorMagenta, ColorMagenta, ColorPurple, ColorPurple, ColorCyan, ColorCyan,
		ColorCyan, ColorPurple, ColorPurple, ColorMagenta, ColorMagenta, ColorOrange,
	}
	lines := splitLines(Logo)
	out := ""
	for i, line := range lines {
		c := colors[i%len(colors)]
		out += lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Bold(true).Render(line) + "\n"
	}
	return out
}

func splitLines(s string) []string {
	out := []string{}
	cur := ""
	for _, r := range s {
		if r == '\n' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}
