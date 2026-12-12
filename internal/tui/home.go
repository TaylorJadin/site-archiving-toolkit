package tui

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/toolkit"
)

// The home screen is the box for adding sites (see add.go) above one list:
// the crawl in progress, then the sites waiting in the queue, then the
// finished crawls. The arrow keys move through all of it, enter shows the
// selected item's log, and x stops, removes or deletes it.

type itemKind int

const (
	itemCurrent itemKind = iota // the crawl in progress, or the crawler being set up
	itemQueued                  // a site waiting in the queue
	itemCrawl                   // a finished (or stopped, or failed) crawl
)

type item struct {
	kind  itemKind
	job   toolkit.Job
	crawl toolkit.Crawl
}

// key identifies an item across refreshes of the list.
func (it item) key() string {
	switch it.kind {
	case itemQueued:
		return "job:" + it.job.File
	case itemCrawl:
		return "crawl:" + it.crawl.Folder
	}
	return "current"
}

// hasCurrent reports whether the top of the list has something to select.
func (m model) hasCurrent() bool {
	return m.building || m.buildErr != nil || m.status.Current != nil
}

// isCrawling reports whether c is the folder of the crawl in progress.
func (m model) isCrawling(c toolkit.Crawl) bool {
	cur := m.status.Current
	return cur != nil && c.Incomplete && c.ID() == cur.ID
}

func (m model) finishedCrawls() []toolkit.Crawl {
	var list []toolkit.Crawl
	for _, c := range m.crawls {
		if !m.isCrawling(c) {
			list = append(list, c)
		}
	}
	return list
}

// items lists everything that can be selected on the home screen, in order.
func (m model) items() []item {
	var items []item
	if m.hasCurrent() {
		items = append(items, item{kind: itemCurrent})
	}
	for _, j := range m.status.Queue {
		items = append(items, item{kind: itemQueued, job: j})
	}
	for _, c := range m.finishedCrawls() {
		items = append(items, item{kind: itemCrawl, crawl: c})
	}
	return items
}

// selectedItem is the item the keys act on: none while the box for adding
// sites has the keyboard.
func (m model) selectedItem() (item, bool) {
	items := m.items()
	if m.inputFocused || m.cursor < 0 || m.cursor >= len(items) {
		return item{}, false
	}
	return items[m.cursor], true
}

// syncCursor finds the selected item again after the list has changed. If
// it's gone (a queued site started, say), the cursor stays where it was.
// After leaving the box for adding sites, the selection stays at the top of
// the list (as the sites just added appear and start) until it's moved.
func (m *model) syncCursor() {
	items := m.items()
	if m.atTop {
		m.cursor = 0
	}
	for i, it := range items {
		if !m.atTop && it.key() == m.selected {
			m.cursor = i
			break
		}
	}
	m.cursor = min(max(m.cursor, 0), max(len(items)-1, 0))
	m.selected = ""
	if len(items) > 0 {
		m.selected = items[m.cursor].key()
	}
	m.scrollToCursor()
}

func (m *model) moveCursor(delta int) {
	m.atTop = false
	m.cursor += delta
	m.selected = ""
	m.syncCursor()
}

// row is one line of the part of the list that scrolls.
type row struct {
	text string
	item int // index in items(), or -1 for headings and spacing
}

// listHeight is how many rows of the queue and finished crawls fit on screen.
func (m model) listHeight() int {
	return max(1, m.bodyHeight()-lipgloss.Height(m.homeTop()))
}

// scrollToCursor scrolls the list so the selected item is on screen.
func (m *model) scrollToCursor() {
	rows := m.listRows()
	h := m.listHeight()
	cursorRow := -1
	for i, r := range rows {
		if r.item == m.cursor {
			cursorRow = i
			break
		}
	}
	switch {
	case cursorRow < 0:
		// The crawl in progress is selected, which is always on screen.
		m.offset = 0
	case cursorRow < m.offset:
		m.offset = cursorRow
		// Show the section's heading too.
		for m.offset > 0 && rows[m.offset-1].item < 0 && cursorRow-m.offset+1 < h {
			m.offset--
		}
	case cursorRow >= m.offset+h:
		m.offset = cursorRow - h + 1
	}
	m.offset = min(max(m.offset, 0), max(len(rows)-h, 0))
}

// isSelected reports whether the i-th item is highlighted.
func (m model) isSelected(i int) bool {
	return !m.inputFocused && i == m.cursor
}

func (m model) updateHome(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	switch k {
	case "up", "k":
		if m.cursor == 0 {
			return m, m.focusInput()
		}
		m.moveCursor(-1)
	case "down", "j":
		m.moveCursor(1)
	case "pgup":
		m.moveCursor(-m.listHeight())
	case "pgdown":
		m.moveCursor(m.listHeight())
	case "home", "g":
		m.moveCursor(-len(m.items()))
	case "end", "G":
		m.moveCursor(len(m.items()))
	case "a":
		return m, m.focusInput()
	case ",":
		m.reloadConfig()
		m.screen = screenSettings
	case "s":
		return m, m.toggleServer()
	case "q":
		return m, tea.Quit
	case "r":
		if m.buildErr != nil {
			return m, m.startBuild(false, true)
		}
	case "enter":
		return m.openItemLog()
	case "x", "delete":
		return m.removeItem()
	case "c":
		if n := len(m.status.Queue); n > 0 {
			m.confirm = &confirmation{
				prompt: fmt.Sprintf("Remove all %s from the queue?", plural(n, "waiting site", "waiting sites")),
				yes: func(m *model) tea.Cmd {
					return clearQueue(m.ctx, m.cfg)
				},
			}
		}
	}
	return m, nil
}

// openItemLog shows the log of the selected item.
func (m model) openItemLog() (tea.Model, tea.Cmd) {
	it, ok := m.selectedItem()
	if !ok {
		return m, nil
	}
	switch it.kind {
	case itemCurrent:
		if m.building || m.buildErr != nil {
			return m.openLog(logTarget{build: true, title: "Crawler setup"})
		}
		if c := m.status.Current; c != nil {
			return m.openLog(logTarget{id: c.ID, title: c.URL})
		}
	case itemQueued:
		m.setFlash(it.job.URL+" hasn't started yet, so it has no log", false)
	case itemCrawl:
		c := it.crawl
		title := c.URL
		if title == "" {
			title = c.Site
		}
		return m.openLog(logTarget{id: c.ID(), title: title + "  " + formatTime(c.Time)})
	}
	return m, nil
}

// removeItem stops the crawl in progress, takes a site out of the queue or
// deletes a finished crawl, asking first unless it's a queued site.
func (m model) removeItem() (tea.Model, tea.Cmd) {
	it, ok := m.selectedItem()
	if !ok {
		return m, nil
	}
	switch it.kind {
	case itemCurrent:
		c := m.status.Current
		if c == nil {
			return m, nil
		}
		m.confirm = &confirmation{
			prompt: fmt.Sprintf("Stop crawling %s?", c.URL),
			yes: func(m *model) tea.Cmd {
				m.busy = "Stopping " + c.URL
				// Let the next refresh start the runner for the rest of the queue.
				m.lastStart = time.Time{}
				return stopCurrent(m.ctx, c.URL)
			},
		}
	case itemQueued:
		return m, removeJob(it.job)
	case itemCrawl:
		c := it.crawl
		m.confirm = &confirmation{
			prompt: fmt.Sprintf("Delete %s (%s)? This can't be undone.", c.Site, formatTime(c.Time)),
			yes: func(m *model) tea.Cmd {
				m.busy = "Deleting " + c.Folder
				delete(m.sizes, c.Folder)
				return deleteCrawl(m.ctx, m.cfg, c)
			},
		}
	}
	return m, nil
}

func (m model) homeHelp() []string {
	if m.inputFocused {
		return []string{"enter", "add to queue", "alt+enter", "new line", "esc", "go to list", "ctrl+c", "quit"}
	}
	var pairs []string
	if it, ok := m.selectedItem(); ok {
		switch it.kind {
		case itemCurrent:
			switch {
			case m.buildErr != nil:
				pairs = []string{"r", "retry", "enter", "log"}
			case m.building:
				pairs = []string{"enter", "log"}
			default:
				pairs = []string{"enter", "log", "x", "stop"}
			}
		case itemQueued:
			pairs = []string{"x", "remove", "c", "clear queue"}
		case itemCrawl:
			pairs = []string{"enter", "log", "x", "delete"}
		}
	}
	preview := "start preview"
	if m.status.Server.Running {
		preview = "stop preview"
	}
	return append(pairs, "a", "add sites", "s", preview, ",", "settings", "q", "quit")
}

// selectedDetail describes the selected item in the footer.
func (m model) selectedDetail() string {
	s := m.styles
	it, ok := m.selectedItem()
	if !ok {
		return ""
	}
	switch it.kind {
	case itemCurrent:
		if c := m.status.Current; c != nil && c.Dir != "" {
			return s.faintText.Render(c.Dir)
		}
	case itemQueued:
		// The list shows the URL, unless it's too long to fit there.
		if lipgloss.Width(it.job.URL) > m.contentWidth()-2 {
			return s.mutedText.Render(it.job.URL)
		}
	case itemCrawl:
		c := it.crawl
		switch {
		case !c.HasArchive:
			return s.faintText.Render(c.Path)
		case m.status.Server.Running:
			// A link to the archive, which most terminals can open.
			u := m.status.Server.URL(url.PathEscape(c.Folder) + "/" + toolkit.ArchiveDir + "/")
			return s.mutedText.Render("View it at ") + s.accentText.Hyperlink(u).Render(u)
		default:
			return s.mutedText.Render("Press s to view it in your browser") + "  " + s.faintText.Render(c.Path)
		}
	}
	return ""
}

// itemLine renders the first line of a list item, with a marker and
// highlight when it's selected and an optional right-aligned part.
func (m model) itemLine(selected bool, left, right string) string {
	w := m.contentWidth()
	avail := w - 2 - lipgloss.Width(right)
	if right != "" {
		avail--
	}
	left = truncate(left, avail)
	gap := max(0, w-2-lipgloss.Width(left)-lipgloss.Width(right))
	if selected {
		// Inner colors would cut the highlight short, so it's drawn plain.
		return m.styles.selected.Render("▸ " + ansi.Strip(left) + strings.Repeat(" ", gap) + ansi.Strip(right))
	}
	return "  " + left + strings.Repeat(" ", gap) + right
}

// compact reports whether the window is too short for the home screen's
// usual spacing.
func (m model) compact() bool {
	return m.bodyHeight() < 14
}

// homeTop renders the box for adding sites and the crawl in progress, which
// stay at the top of the screen while the rest of the list scrolls.
func (m model) homeTop() string {
	s := m.styles
	w := m.contentWidth()
	sel := m.hasCurrent() && m.isSelected(0)
	indent := func(text string) string { return truncate("    "+text, w) }

	lines := []string{"", m.inputBox(), ""}
	if m.compact() {
		lines = []string{m.inputBox()}
	}
	switch c := m.status.Current; {
	case m.buildErr != nil:
		lines = append(lines,
			m.itemLine(sel, s.errText.Bold(true).Render("✗ Couldn't get the crawler ready"), ""),
			indent(s.errText.Render(firstLine(m.buildErr.Error()))),
			indent(s.mutedText.Render("Press r to retry, or enter to see what went wrong.")))
	case m.building:
		last := ""
		if n := len(m.buildLines); n > 0 {
			last = m.buildLines[n-1]
		}
		lines = append(lines, m.itemLine(sel, m.spinner.View()+" "+s.heading.Render("Getting the crawler ready"), ""))
		if !m.compact() {
			lines = append(lines, indent(s.mutedText.Render("This only happens the first time (or after an update) and can take a few minutes.")))
		}
		lines = append(lines, indent(s.faintText.Render(last)))
	case c != nil:
		elapsed := ""
		if !c.Started.IsZero() {
			elapsed = humanDuration(time.Since(c.Started))
		}
		lines = append(lines,
			m.itemLine(sel, m.spinner.View()+" "+s.heading.Render("Crawling ")+s.accentText.Render(c.URL), s.mutedText.Render(elapsed)),
			indent(m.crawlProgress(c)))
	case m.status.RunnerRunning || m.starting:
		lines = append(lines, "  "+m.spinner.View()+" "+s.heading.Render("Starting the crawler…"))
	default:
		lines = append(lines, "  "+s.mutedText.Render("Nothing is being crawled"))
	}
	return strings.Join(append(lines, ""), "\n")
}

func (m model) crawlProgress(c *toolkit.Current) string {
	s := m.styles
	switch c.State {
	case "", "starting":
		return s.mutedText.Render("Starting Browsertrix Crawler…")
	case "crawling":
		if c.Stats == nil || c.Stats.Total == 0 {
			return s.mutedText.Render("Finding pages…")
		}
		bar := progress.New(progress.WithWidth(min(40, max(10, m.contentWidth()-40))), progress.WithoutPercentage(),
			progress.WithColors(s.accent), progress.WithFillCharacters('█', '░'))
		detail := fmt.Sprintf("  %d of %d pages", c.Stats.Crawled, c.Stats.Total)
		if c.Stats.Failed > 0 {
			detail += fmt.Sprintf(" · %d failed", c.Stats.Failed)
		}
		return bar.ViewAs(float64(c.Stats.Crawled)/float64(c.Stats.Total)) + s.mutedText.Render(detail)
	case "saving":
		return s.mutedText.Render("Saving the archive…")
	case "zipping":
		return s.mutedText.Render("Making the zip file…")
	}
	return s.mutedText.Render(c.State)
}

// listRows renders the queue and the finished crawls.
func (m model) listRows() []row {
	s := m.styles
	w := m.contentWidth()
	var rows []row
	add := func(text string, item int) { rows = append(rows, row{text: text, item: item}) }

	i := 0
	if m.hasCurrent() {
		i = 1
	}

	if q := m.status.Queue; len(q) > 0 {
		add(s.heading.Render("Waiting")+s.mutedText.Render(fmt.Sprintf("  %d", len(q))), -1)
		for _, j := range q {
			add(m.itemLine(m.isSelected(i), s.text.Render(j.URL), ""), i)
			i++
		}
		add("", -1)
	}

	crawls := m.finishedCrawls()
	var total int64
	for _, c := range crawls {
		total += m.sizes[c.Folder]
	}
	summary := fmt.Sprintf("  %d", len(crawls))
	if total > 0 {
		summary += " · " + humanBytes(total)
	}
	add(truncate(s.heading.Render("Finished crawls")+s.mutedText.Render(summary), w), -1)
	switch {
	case m.crawlsErr != nil:
		add(truncate("  "+s.errText.Render(m.crawlsErr.Error()), w), -1)
	case len(crawls) == 0:
		add(truncate("  "+s.mutedText.Render("None yet. They'll be saved to "+m.cfg.CrawlsDir()), w), -1)
	}
	timeW, when := 16, formatTime
	if w < 64 {
		timeW, when = 10, formatTimeShort
	}
	for _, c := range crawls {
		size := ""
		if v, ok := m.sizes[c.Folder]; ok {
			size = humanBytes(v)
		}
		state := s.okText.Render("complete")
		switch {
		case c.Incomplete && c.Result == "failed":
			state = s.errText.Render("failed")
		case c.Incomplete:
			state = s.warnText.Render("incomplete")
		case c.Result == "finished with errors":
			state = s.warnText.Render("with errors")
		case !c.HasArchive:
			state = s.faintText.Render("no archive")
		}
		left := s.mutedText.Render(padRight(when(c.Time), timeW)) + s.text.Render(c.Site)
		right := s.mutedText.Render(fmt.Sprintf("%9s", size)) + "  " + padRight(state, 11)
		add(m.itemLine(m.isSelected(i), left, right), i)
		i++
	}
	return rows
}

func (m model) viewHome(height int) string {
	top := m.homeTop()
	rows := m.listRows()
	h := max(0, height-lipgloss.Height(top))
	start := min(m.offset, len(rows))
	end := min(len(rows), start+h)
	lines := []string{top}
	for _, r := range rows[start:end] {
		lines = append(lines, r.text)
	}
	return lipgloss.NewStyle().MaxHeight(height).Render(strings.Join(lines, "\n"))
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
