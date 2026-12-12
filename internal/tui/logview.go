package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/toolkit"
)

// logTarget is the log shown on the log screen: a crawl's, or the output of
// building the crawler.
type logTarget struct {
	build bool
	id    string // crawl folder name without the INCOMPLETE- prefix
	title string
}

func (m model) openLog(t logTarget) (tea.Model, tea.Cmd) {
	m.screen = screenLog
	m.logFor = t
	m.logLines, m.logFound = nil, false
	m.logView.SetContentLines(nil)
	m.syncLogView()
	if t.build {
		return m, nil
	}
	m.logLoading = true
	return m, loadLog(m.cfg, t.id)
}

func (m model) updateLog(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "enter", "backspace":
		m.goHome()
		return m, nil
	case "home", "g":
		m.logView.GotoTop()
		return m, nil
	case "end", "G":
		m.logView.GotoBottom()
		return m, nil
	}
	var cmd tea.Cmd
	m.logView, cmd = m.logView.Update(msg)
	return m, cmd
}

// logHeading is the title above the log, with the crawl's progress below it
// when it's the crawl in progress.
func (m model) logHeading() string {
	s := m.styles
	if m.logFor.build {
		state := s.mutedText.Render("  done")
		switch {
		case m.building:
			state = "  " + m.spinner.View()
		case m.buildErr != nil:
			state = s.errText.Render("  failed")
		}
		return s.heading.Render(m.logFor.title) + state
	}
	w := m.contentWidth()
	heading := truncate(s.heading.Render(m.logFor.title), w)
	if c := m.status.Current; c != nil && c.ID == m.logFor.id {
		heading = truncate(m.spinner.View()+" "+s.heading.Render(m.logFor.title), w) + "\n" +
			truncate("  "+m.crawlProgress(c), w)
	}
	return heading
}

// syncLogView sizes the log viewport to the screen and fills it with the log,
// staying scrolled to the bottom unless the user has scrolled up.
func (m *model) syncLogView() {
	if m.width == 0 {
		return
	}
	w := m.contentWidth()
	m.logView.SetWidth(w)
	// The heading, with a blank line above and below it.
	m.logView.SetHeight(max(1, m.bodyHeight()-2-lipgloss.Height(m.logHeading())))

	s := m.styles
	var lines []string
	switch {
	case m.logFor.build:
		for _, l := range m.buildLines {
			lines = append(lines, truncate(s.mutedText.Render(l), w))
		}
	default:
		for _, l := range m.logLines {
			style := s.mutedText
			switch l.level {
			case toolkit.LevelWarn:
				style = s.warnText
			case toolkit.LevelError:
				style = s.errText
			}
			lines = append(lines, truncate(style.Render(l.text), w))
		}
	}
	if len(lines) == 0 {
		switch {
		case m.logFor.build || m.logLoading:
			lines = []string{s.faintText.Render("Waiting for output…")}
		case !m.logFound:
			lines = []string{s.faintText.Render("There's no log for this crawl.")}
		}
	}
	follow := m.logView.AtBottom() || m.logView.TotalLineCount() <= m.logView.Height()
	m.logView.SetContentLines(lines)
	if follow {
		m.logView.GotoBottom()
	}
}

func (m model) viewLog(height int) string {
	return lipgloss.NewStyle().MaxHeight(height).Render(
		strings.Join([]string{"", m.logHeading(), "", m.logView.View()}, "\n"))
}
