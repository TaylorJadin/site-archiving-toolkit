package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// The keyboard shortcuts, shown over any screen by ? (except while typing).
// Nothing on screen mentions it: it's for people who press ? to find out, as
// in vim, less and the like.

type shortcut struct{ keys, does string }

type shortcutGroup struct {
	title     string
	shortcuts []shortcut
}

var shortcuts = []shortcutGroup{
	{"The list", []shortcut{
		{"↑ ↓ j k", "Move"},
		{"pgup pgdn", "Move a page"},
		{"g G home end", "Top or bottom"},
		{"↵ → l", "Open"},
		{"↵ on the server", "Start, stop or serve all"},
		{"d delete backspace", "Stop, remove or delete"},
		{"x", "Clear the queue"},
		{"esc a i o", "Add sites"},
		{"c z", "Copy link or zip link"},
		{"r", "Retry crawler setup"},
	}},
	{"Adding sites", []shortcut{
		{"↵", "Add to the queue"},
		{"shift+↵ alt+↵ ctrl+j", "New line"},
		{"esc", "Go to the list"},
		{"ctrl+c", "Quit"},
	}},
	{"A crawl", []shortcut{
		{"esc ← h", "Back"},
		{"↑ ↓ j k pgup pgdn", "Scroll the log"},
		{"g G home end", "Top or bottom"},
		{"↵", "Serve only it, or stop"},
		{"c z", "Copy link or zip link"},
		{"d delete backspace", "Stop or delete"},
	}},
	{"Settings", []shortcut{
		{"↑ ↓ j k", "Move"},
		{"↵ space → l", "Change"},
		{"r", "Reset to the default"},
		{"u", "Update the crawler"},
		{"esc ← h", "Back"},
	}},
	{"Anywhere", []shortcut{
		{"s", "Settings"},
		{"y n", "Answer a question"},
		{"?", "These shortcuts"},
		{"q", "Quit"},
	}},
}

// canShowHelp reports whether ? shows the shortcuts rather than typing a ?.
func (m model) canShowHelp() bool {
	return m.confirm == nil && m.dockerChecked && m.dockerErr == nil &&
		!(m.screen == screenHome && m.inputFocused) && !(m.screen == screenSettings && m.editing)
}

// updateHelp handles keys while the shortcuts are showing.
func (m model) updateHelp(k string) (tea.Model, tea.Cmd) {
	page := max(1, m.bodyHeight()-1)
	switch k {
	case "esc", "?", "enter", "left", "h":
		m.help = false
	case "q":
		return m, tea.Quit
	case "up", "k":
		m.helpOffset--
	case "down", "j":
		m.helpOffset++
	case "pgup":
		m.helpOffset -= page
	case "pgdown", "space":
		m.helpOffset += page
	case "home", "g":
		m.helpOffset = 0
	case "end", "G":
		m.helpOffset = len(m.helpLines())
	}
	m.helpOffset = min(max(0, m.helpOffset), max(0, len(m.helpLines())-m.bodyHeight()))
	return m, nil
}

// helpLines are the shortcuts, in two columns if the window is wide enough.
func (m model) helpLines() []string {
	s := m.styles
	// column lays out groups of shortcuts, with their keys lined up.
	column := func(groups []shortcutGroup) []string {
		keysW := 0
		for _, g := range groups {
			for _, sc := range g.shortcuts {
				keysW = max(keysW, lipgloss.Width(sc.keys))
			}
		}
		var lines []string
		for i, g := range groups {
			if i > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, s.heading.Render(g.title))
			for _, sc := range g.shortcuts {
				lines = append(lines, "  "+s.accentText.Bold(true).Render(padRight(sc.keys, keysW+2))+s.text.Render(sc.does))
			}
		}
		return lines
	}
	width := func(lines []string) int {
		w := 0
		for _, l := range lines {
			w = max(w, lipgloss.Width(l))
		}
		return w
	}

	// Two columns if they fit side by side and in the window's height, with
	// the groups split between them as evenly as they go. Otherwise one,
	// which scrolls.
	w := m.contentWidth()
	var left, right []string
	for split := 1; split < len(shortcuts); split++ {
		l, r := column(shortcuts[:split]), column(shortcuts[split:])
		if width(l)+4+width(r) > w || max(len(l), len(r)) > m.bodyHeight() {
			continue
		}
		if left == nil || max(len(l), len(r)) < max(len(left), len(right)) {
			left, right = l, r
		}
	}
	if left == nil {
		lines := column(shortcuts)
		for i, l := range lines {
			lines[i] = truncate(l, w)
		}
		return lines
	}
	leftW := width(left)
	lines := make([]string, max(len(left), len(right)))
	for i := range lines {
		var l, r string
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		lines[i] = padRight(l, leftW+4) + r
	}
	return lines
}

// viewHelp shows the shortcuts, from where they've been scrolled to.
func (m model) viewHelp(height int) string {
	lines := m.helpLines()
	start := min(m.helpOffset, max(0, len(lines)-height))
	return strings.Join(lines[start:min(len(lines), start+height)], "\n")
}
