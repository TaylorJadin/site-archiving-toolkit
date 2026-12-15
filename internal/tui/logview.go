package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/toolkit"
)

// The log screen shows one crawl: what's happening to it, what can be done
// with it, and its log. From here (with enter) a finished crawl's archive can
// be served on its own by the web server (see toolkit/server.go), which gives
// it a link to view it in a browser and one to download it as a zip file. It
// also shows the log of setting up the crawler.

// logTarget is what the log screen shows: a crawl, or the crawler build.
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

// viewingCurrent reports whether the log screen shows the crawl in progress.
func (m model) viewingCurrent() (*toolkit.Current, bool) {
	c := m.status.Current
	return c, !m.logFor.build && c != nil && c.ID == m.logFor.id
}

// viewedCrawl is the finished crawl on the log screen, if it shows one. The
// crawl in progress becomes one when it finishes.
func (m model) viewedCrawl() (toolkit.Crawl, bool) {
	if m.logFor.build {
		return toolkit.Crawl{}, false
	}
	if _, ok := m.viewingCurrent(); ok {
		return toolkit.Crawl{}, false
	}
	for _, c := range m.finishedCrawls() {
		if c.ID() == m.logFor.id {
			return c, true
		}
	}
	return toolkit.Crawl{}, false
}

// canServe reports whether a crawl has an archive the server can serve.
func canServe(c toolkit.Crawl) bool {
	return c.HasArchive && !c.Incomplete
}

// viewedLinks are the links to the archive on the log screen, while the
// server serves it.
func (m model) viewedLinks() (toolkit.Links, bool) {
	c, ok := m.viewedCrawl()
	if !ok {
		return toolkit.Links{}, false
	}
	return m.status.Server.Links(m.cfg, c)
}

func (m model) updateLog(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "left", "h":
		m.goHome()
		return m, nil
	case "q":
		return m, tea.Quit
	case "s":
		m.openSettings()
		return m, nil
	case "home", "g":
		m.logView.GotoTop()
		return m, nil
	case "end", "G":
		m.logView.GotoBottom()
		return m, nil
	case "enter":
		m.askServeViewed()
		return m, nil
	case "c":
		if l, ok := m.viewedLinks(); ok {
			m.setFlash("Copied the link to the archive", false)
			return m, copyLink(l.Archive)
		}
		return m, nil
	case "z":
		if l, ok := m.viewedLinks(); ok {
			m.setFlash("Copied the link to the zip file", false)
			return m, copyLink(l.Zip)
		}
		return m, nil
	case "d", "delete", "backspace":
		if c, ok := m.viewingCurrent(); ok {
			m.confirmStop(c)
		} else if c, ok := m.viewedCrawl(); ok {
			m.confirmDelete(c)
		}
		return m, nil
	case "r":
		if m.logFor.build && m.buildErr != nil && !m.building {
			return m, m.startBuild(false, true)
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.logView, cmd = m.logView.Update(msg)
	return m, cmd
}

// askServeViewed asks whether to serve just the archive on the log screen
// (instead of all of them, or another one), or to stop the server if that's
// what it's serving already.
func (m *model) askServeViewed() {
	c, ok := m.viewedCrawl()
	if !ok || !canServe(c) || m.busy != "" {
		return
	}
	var prompt string
	switch st := m.status.Server; {
	case st.ServingOnly(m.cfg, c.Folder):
		m.confirmStopServer()
		return
	case st.ServingAll(m.cfg):
		prompt = fmt.Sprintf("Serve only %s instead of all archives?", c.Site)
	case st.RunningFor(m.cfg):
		prompt = fmt.Sprintf("Serve %s instead of %s?", c.Site, m.servedName())
	default:
		prompt = fmt.Sprintf("Start the server to view %s in a browser?", c.Site)
	}
	m.confirm = &confirmation{
		prompt: prompt,
		yes: func(m *model) tea.Cmd {
			m.reloadConfig()
			m.busy = "Serving " + c.Site
			return serveCrawl(m.ctx, m.cfg, c)
		},
	}
}

func (m model) logButtons() []button {
	buttons := []button{{"esc", "Back"}}
	end := []button{{"s", "Settings"}, {"q", "Quit"}}
	if m.logFor.build {
		if m.buildErr != nil && !m.building {
			buttons = append(buttons, button{"r", "Retry"})
		}
		return append(buttons, end...)
	}
	if _, ok := m.viewingCurrent(); ok {
		return append(buttons, append([]button{{"d", "Stop"}}, end...)...)
	}
	c, ok := m.viewedCrawl()
	if !ok {
		return append(buttons, end...)
	}
	if !canServe(c) {
		return append(append(buttons, button{"d", "Delete"}), end...)
	}
	switch st := m.status.Server; {
	case st.ServingOnly(m.cfg, c.Folder):
		return servableButtons("Stop server")
	case st.ServingAll(m.cfg):
		return servableButtons("Serve only this")
	}
	return servableButtons("Serve archive")
}

// servableButtons are the buttons on the screen of a crawl that can be
// served, with what enter does there. c and z (copying its links while it's
// served) have no buttons: they're for people who look for them (see
// help.go).
func servableButtons(enter string) []button {
	return []button{{"esc", "Back"}, {"enter", enter}, groupBreak, {"d", "Delete"}, {"s", "Settings"}, {"q", "Quit"}}
}

// logTop is everything above the log: the crawl's title, state and folder,
// and how to see its archive.
func (m model) logTop() string {
	s := m.styles
	w := m.contentWidth()
	var lines []string
	switch {
	case m.logFor.build:
		state := s.mutedText.Render("  done")
		switch {
		case m.building:
			state = "  " + m.spinner.View()
		case m.buildErr != nil:
			state = s.errText.Render("  failed")
		}
		lines = append(lines, s.heading.Render(m.logFor.title)+state)
	default:
		if c, ok := m.viewingCurrent(); ok {
			lines = append(lines,
				m.spinner.View()+" "+s.heading.Render(m.logFor.title),
				"  "+m.crawlProgress(c))
			if c.Dir != "" {
				lines = append(lines, s.faintText.Render(truncateStart(c.Dir, w)))
			}
			break
		}
		lines = append(lines, s.heading.Render(m.logFor.title))
		if c, ok := m.viewedCrawl(); ok {
			summary := []string{s.mutedText.Render(formatTime(c.Time)), m.crawlState(c)}
			if size, ok := m.sizes[c.Folder]; ok {
				summary = append(summary, s.mutedText.Render(humanBytes(size)))
			}
			lines = append(lines, strings.Join(summary, s.faintText.Render(" · ")))
			if c.Path != "" {
				lines = append(lines, s.faintText.Render(truncateStart(c.Path, w)))
			}
		}
	}
	for i, l := range lines {
		lines[i] = truncate(l, w)
	}
	if more := m.archiveLines(); len(more) > 0 {
		lines = append(append(lines, ""), more...)
	}
	label := s.mutedText.Render("Log ")
	lines = append(lines, "", label+s.rule.Render(strings.Repeat("─", max(0, w-lipgloss.Width(label)))))
	return strings.Join(lines, "\n")
}

// archiveLines are the links to the archive on the log screen, or how to get
// them.
func (m model) archiveLines() []string {
	s := m.styles
	w := m.contentWidth()
	c, ok := m.viewedCrawl()
	if !ok || !canServe(c) {
		return nil
	}
	if l, ok := m.viewedLinks(); ok {
		lines := m.linkLines([][2]string{{"Link", l.Archive}, {"Zip file", l.Zip}})
		if m.cfg.Get(config.ServerPassword) != "" {
			lines = append(lines, m.noteLines("Password protected · username "+config.ServerUsername)...)
		}
		return lines
	}
	note := "Press enter to serve this archive, to view it in a browser or download it as a zip file."
	if m.serverMode() == serverOne {
		note = "The server is serving " + m.servedName() + ". Press enter to serve this archive instead."
	}
	return strings.Split(s.mutedText.Width(w).Render(note), "\n")
}

// linkLabelWidth is the width of the labels in front of links.
const linkLabelWidth = 11

// linkLines shows labelled links, which can be clicked to open them.
func (m model) linkLines(links [][2]string) []string {
	s := m.styles
	w := m.contentWidth()
	var lines []string
	for i, l := range links {
		url := truncate(s.link.Hyperlink(l[1]).Render(l[1]), w-linkLabelWidth)
		lines = append(lines, s.text.Render(padRight(l[0], linkLabelWidth))+mark(zone{zoneLink, i}, url))
	}
	return lines
}

// noteLines is a faint note under links, lined up with them.
func (m model) noteLines(note string) []string {
	var lines []string
	for _, n := range strings.Split(m.styles.faintText.Width(m.contentWidth()-linkLabelWidth).Render(note), "\n") {
		lines = append(lines, strings.Repeat(" ", linkLabelWidth)+n)
	}
	return lines
}

// syncLogView sizes the log viewport to the screen and fills it with the log,
// staying scrolled to the bottom unless the user has scrolled up.
func (m *model) syncLogView() {
	if m.width == 0 {
		return
	}
	w := m.contentWidth()
	m.logView.SetWidth(w)
	m.logView.SetHeight(m.logViewHeight())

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

// logViewHeight is the height left for the log under the top part.
func (m model) logViewHeight() int {
	return max(1, m.bodyHeight()-lipgloss.Height(m.logTop()))
}

func (m model) viewLog(height int) string {
	// The buttons can take more rows or fewer as the crawl changes, so the
	// log fits itself to what's left each time.
	v := m.logView
	v.SetHeight(m.logViewHeight())
	return lipgloss.NewStyle().MaxHeight(height).Render(
		strings.Join([]string{m.logTop(), v.View()}, "\n"))
}
