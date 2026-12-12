package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type styles struct {
	accent, muted, faint, ok, warn, err color.Color

	title      lipgloss.Style
	rule       lipgloss.Style
	heading    lipgloss.Style
	text       lipgloss.Style
	mutedText  lipgloss.Style
	faintText  lipgloss.Style
	okText     lipgloss.Style
	warnText   lipgloss.Style
	errText    lipgloss.Style
	accentText lipgloss.Style
	selected   lipgloss.Style
	key        lipgloss.Style
	box        lipgloss.Style
	focusedBox lipgloss.Style
	badge      lipgloss.Style
	flashOK    lipgloss.Style
	flashErr   lipgloss.Style
	confirm    lipgloss.Style
}

func newStyles(dark bool) styles {
	ld := lipgloss.LightDark(dark)
	s := styles{
		accent: ld(lipgloss.Color("#5B4CC4"), lipgloss.Color("#A496FF")),
		muted:  ld(lipgloss.Color("#5F6368"), lipgloss.Color("#A0A4AB")),
		faint:  ld(lipgloss.Color("#B5B8BD"), lipgloss.Color("#4A4D52")), // rules and borders
		ok:     ld(lipgloss.Color("#1E7F3C"), lipgloss.Color("#5FD38A")),
		warn:   ld(lipgloss.Color("#9A6700"), lipgloss.Color("#F2C55C")),
		err:    ld(lipgloss.Color("#C62828"), lipgloss.Color("#FF7B72")),
	}
	text := ld(lipgloss.Color("#1F2328"), lipgloss.Color("#E6E8EB"))
	// Dimmer than muted, but still readable (unlike faint).
	subtle := ld(lipgloss.Color("#7D8187"), lipgloss.Color("#787D85"))
	selectedBg := ld(lipgloss.Color("#ECE9FF"), lipgloss.Color("#2E2A4F"))

	s.title = lipgloss.NewStyle().Bold(true).Foreground(s.accent)
	s.rule = lipgloss.NewStyle().Foreground(s.faint)
	s.heading = lipgloss.NewStyle().Bold(true).Foreground(text)
	s.text = lipgloss.NewStyle().Foreground(text)
	s.mutedText = lipgloss.NewStyle().Foreground(s.muted)
	s.faintText = lipgloss.NewStyle().Foreground(subtle)
	s.okText = lipgloss.NewStyle().Foreground(s.ok)
	s.warnText = lipgloss.NewStyle().Foreground(s.warn)
	s.errText = lipgloss.NewStyle().Foreground(s.err)
	s.accentText = lipgloss.NewStyle().Foreground(s.accent)
	s.selected = lipgloss.NewStyle().Background(selectedBg).Foreground(text)
	s.key = lipgloss.NewStyle().Bold(true).Foreground(text)
	s.box = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(s.faint).Padding(0, 1)
	s.focusedBox = s.box.BorderForeground(s.accent)
	s.badge = lipgloss.NewStyle().Bold(true).Padding(0, 1)
	s.flashOK = lipgloss.NewStyle().Foreground(s.ok)
	s.flashErr = lipgloss.NewStyle().Foreground(s.err)
	s.confirm = lipgloss.NewStyle().Bold(true).Foreground(s.warn)
	return s
}

// helpFit renders key hints like "enter log · q quit" as key, description
// pairs, in as much of width as they fit (0 for no limit). The last hint is
// how to quit or go back, so it's always kept; the ones before it are left
// out from the end.
func (s styles) helpFit(width int, pairs ...string) string {
	if len(pairs) < 2 {
		return ""
	}
	sep := s.faintText.Render(" · ")
	hint := func(i int) string { return s.key.Render(pairs[i]) + " " + s.mutedText.Render(pairs[i+1]) }
	lastAt := len(pairs) - 2
	last := hint(lastAt)
	line := ""
	for i := 0; i < lastAt; i += 2 {
		next := line + hint(i) + sep
		if width > 0 && lipgloss.Width(next+last) > width {
			break
		}
		line = next
	}
	return line + last
}

func truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(s, width, "…")
}

// padRight pads a possibly styled string with spaces to a display width.
func padRight(s string, width int) string {
	if w := lipgloss.Width(s); w < width {
		return s + strings.Repeat(" ", width-w)
	}
	return s
}

func humanBytes(n int64) string {
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "kMGTPE"[exp])
}

func humanDuration(d time.Duration) string {
	d = d.Round(time.Second)
	h, m, sec := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	if h > 0 {
		return fmt.Sprintf("%dh %02dm %02ds", h, m, sec)
	}
	if m > 0 {
		return fmt.Sprintf("%dm %02ds", m, sec)
	}
	return fmt.Sprintf("%ds", sec)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// formatTimeShort is formatTime for narrow windows.
func formatTimeShort(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("3:04 PM")
	}
	if t.Year() == now.Year() {
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2006")
}

// formatTime shows the time for today's dates and the date otherwise.
func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("Today 3:04 PM")
	}
	if t.Year() == now.Year() {
		return t.Format("Jan 2 3:04 PM")
	}
	return t.Format("Jan 2, 2006")
}
