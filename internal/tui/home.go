package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/toolkit"
)

// The home screen is the box for adding sites (see add.go) above one list:
// the queue (the crawl in progress, then the sites waiting), then the web
// server, then the finished crawls. The arrow keys (or a click) move through
// all of it, enter or → (or clicking the selected item) opens the selected
// crawl, and d, delete or backspace stops, removes or deletes it. x clears
// the queue, stopping the crawl in progress too. enter on the web server's
// status starts it (serving every archive) or stops it, and on what it's
// serving switches from one archive to all of them, or stops it. c and z copy
// the selected item's link and zip link while the server serves it.

type itemKind int

const (
	itemCurrent itemKind = iota // the crawl in progress, or the crawler being set up
	itemQueued                  // a site waiting in the queue
	itemServer                  // the web server's status: up or down
	itemServing                 // what the web server serves, with its links (while it's up)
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
	case itemServer:
		return "server"
	case itemServing:
		return "serving"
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
	items = append(items, item{kind: itemServer})
	if m.serverOn() {
		items = append(items, item{kind: itemServing})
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

// clickItem selects the item with this key, or does what enter does to it
// if it's already selected.
func (m model) clickItem(key string) (tea.Model, tea.Cmd) {
	if !m.inputFocused && key == m.selected {
		return m.activateItem()
	}
	for i, it := range m.items() {
		if it.key() == key {
			if m.inputFocused {
				m.inputFocused = false
				m.input.Blur()
			}
			m.atTop = false
			m.cursor, m.selected = i, key
			m.syncCursor()
			break
		}
	}
	return m, nil
}

// row is one line of the part of the list that scrolls.
type row struct {
	text string
	item int // index in items() of the item it's (part of), or -1 for headings and spacing
}

// listHeight is how many rows of the list fit on screen under the box.
func (m model) listHeight() int {
	return max(1, m.bodyHeight()-lipgloss.Height(m.homeTop()))
}

// scrollToCursor scrolls the list so the selected item is on screen, with
// the link under it if it has one.
func (m *model) scrollToCursor() {
	rows := m.listRows()
	h := m.listHeight()
	first, last := -1, -1
	for i, r := range rows {
		if r.item == m.cursor {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	switch {
	case first < 0:
		// Nothing is selected.
		m.offset = 0
	case first < m.offset:
		m.offset = first
		// Show the section's heading too.
		for m.offset > 0 && rows[m.offset-1].item < 0 && last-m.offset+1 < h {
			m.offset--
		}
	case last >= m.offset+h:
		m.offset = min(first, last-h+1)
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
		// ↑ from the top of the list goes up to the box, but k doesn't, so
		// it can't type into the box by surprise.
		if m.cursor == 0 && k == "up" {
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
	case "esc", "a", "i", "o":
		// esc goes back and forth between the list and the box.
		return m, m.focusInput()
	case "s":
		m.openSettings()
	case "c":
		if links := m.selectedLinks(); len(links) > 0 {
			if it, _ := m.selectedItem(); it.kind == itemCrawl {
				m.setFlash("Copied the link to the archive", false)
			} else {
				m.setFlash("Copied the server link", false)
			}
			return m, copyLink(links[0])
		}
	case "z":
		if links := m.selectedLinks(); len(links) > 1 {
			m.setFlash("Copied the link to the zip file", false)
			return m, copyLink(links[1])
		}
	case "q":
		return m, tea.Quit
	case "r":
		if m.buildErr != nil {
			return m, m.startBuild(false, true)
		}
	case "enter":
		return m.activateItem()
	case "right", "l":
		return m.openItemLog()
	case "d", "delete", "backspace":
		return m.removeItem()
	case "x":
		m.confirmClearQueue()
	}
	return m, nil
}

// confirmClearQueue asks whether to clear the queue: to remove the sites
// waiting in it and stop the crawl in progress.
func (m *model) confirmClearQueue() {
	n, c := len(m.status.Queue), m.status.Current
	waiting := plural(n, "waiting site", "waiting sites")
	var prompt, site string
	if c != nil {
		site = c.URL
	}
	switch {
	case c == nil && n == 0:
		m.setFlash("Nothing is in the queue", false)
		return
	case c == nil:
		prompt = fmt.Sprintf("Remove all %s from the queue?", waiting)
	case n == 0:
		prompt = fmt.Sprintf("Stop crawling %s?", site)
	default:
		prompt = fmt.Sprintf("Stop crawling %s and remove %s from the queue?", site, waiting)
	}
	stop := c != nil || m.status.RunnerRunning
	m.confirm = &confirmation{
		prompt: prompt,
		yes: func(m *model) tea.Cmd {
			m.busy = "Clearing the queue"
			return clearQueue(m.ctx, m.cfg, stop, site)
		},
	}
}

// activateItem does what enter does to the selected item: starts, stops or
// switches the web server, or opens anything else.
func (m model) activateItem() (tea.Model, tea.Cmd) {
	switch it, _ := m.selectedItem(); it.kind {
	case itemServer:
		m.askServer()
		return m, nil
	case itemServing:
		m.askServing()
		return m, nil
	}
	return m.openItemLog()
}

// selectedLinks are the link and zip link of the selected item, if the
// server serves it: the server's own (see serverLinks), or a finished
// crawl's.
func (m model) selectedLinks() []string {
	it, ok := m.selectedItem()
	if !ok {
		return nil
	}
	switch it.kind {
	case itemServer, itemServing:
		return m.serverLinks()
	case itemCrawl:
		if l, ok := m.status.Server.Links(m.cfg, it.crawl); ok {
			return []string{l.Archive, l.Zip}
		}
	}
	return nil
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
		return m.openLog(logTarget{id: c.ID(), title: title})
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
		if c := m.status.Current; c != nil {
			m.confirmStop(c)
		}
	case itemQueued:
		return m, removeJob(it.job)
	case itemCrawl:
		m.confirmDelete(it.crawl)
	}
	return m, nil
}

// confirmStop asks whether to stop the crawl in progress.
func (m *model) confirmStop(c *toolkit.Current) {
	m.confirm = &confirmation{
		prompt: fmt.Sprintf("Stop crawling %s?", c.URL),
		yes: func(m *model) tea.Cmd {
			m.busy = "Stopping " + c.URL
			// Let the next refresh start the runner for the rest of the queue.
			m.lastStart = time.Time{}
			return stopCurrent(m.ctx, c.URL)
		},
	}
}

// serverMode is what the web server is doing for this folder.
type serverMode int

const (
	serverOff serverMode = iota
	serverAll            // serving every archive
	serverOne            // serving one archive
)

func (m model) serverMode() serverMode {
	switch st := m.status.Server; {
	case st.ServingAll(m.cfg):
		return serverAll
	case st.RunningFor(m.cfg):
		return serverOne
	}
	return serverOff
}

// askServer asks whether to start the web server, serving every archive, or
// to stop it if it's up: what enter does on its status in the list.
func (m *model) askServer() {
	if m.busy != "" {
		return
	}
	if m.serverOn() {
		m.confirmStopServer()
		return
	}
	m.confirmServeAll("Start the server to view all archives in a browser?")
}

// askServing asks whether to serve every archive instead of just one, or to
// stop the server if it's serving them all: what enter does on what it's
// serving in the list.
func (m *model) askServing() {
	if m.busy != "" {
		return
	}
	if m.serverMode() == serverOne {
		m.confirmServeAll(fmt.Sprintf("Serve all archives instead of just %s?", m.servedName()))
		return
	}
	m.confirmStopServer()
}

// confirmServeAll asks a question and, if the answer is yes, has the server
// serve every archive.
func (m *model) confirmServeAll(prompt string) {
	m.confirm = &confirmation{
		prompt: prompt,
		yes: func(m *model) tea.Cmd {
			m.reloadConfig()
			m.busy = "Starting the server"
			return serveAll(m.ctx, m.cfg)
		},
	}
}

// confirmStopServer asks whether to stop the web server.
func (m *model) confirmStopServer() {
	what := "all archives"
	if m.serverMode() == serverOne {
		what = m.servedName()
	}
	m.confirm = &confirmation{
		prompt: fmt.Sprintf("Stop serving %s?", what),
		yes: func(m *model) tea.Cmd {
			m.busy = "Stopping the server"
			return stopServer(m.ctx)
		},
	}
}

// confirmDelete asks whether to delete a finished crawl.
func (m *model) confirmDelete(c toolkit.Crawl) {
	m.confirm = &confirmation{
		prompt: fmt.Sprintf("Delete %s (%s)? This can't be undone.", c.Site, formatTime(c.Time)),
		yes: func(m *model) tea.Cmd {
			m.goHome()
			m.busy = "Deleting " + c.Folder
			delete(m.sizes, c.Folder)
			return deleteCrawl(m.ctx, m.cfg, c)
		},
	}
}

func (m model) homeButtons() []button {
	if m.inputFocused {
		return m.boxButtons()
	}
	it, ok := m.selectedItem()
	return m.listButtons(it, ok, m.serverMode())
}

// boxButtons are the home screen's buttons while the box has the keyboard.
// Keys type into the box, so quitting takes ctrl+c. shift+enter (or
// alt+enter, or ctrl+j) starts a new line, but that's left out to keep the
// buttons simple.
func (m model) boxButtons() []button {
	return []button{{"esc", "Go to list"}, {"enter", "Add to queue"}, {"ctrl+c", "Quit"}}
}

// listButtons are the home screen's buttons while the list has the keyboard,
// with it selected (if selected is set) and the server doing mode.
func (m model) listButtons(it item, selected bool, mode serverMode) []button {
	buttons := []button{{"esc", "Add sites"}}
	if selected {
		switch it.kind {
		case itemCurrent:
			switch {
			case m.buildErr != nil:
				buttons = append(buttons, button{"r", "Retry"}, button{"enter", "Log"})
			case m.building:
				buttons = append(buttons, button{"enter", "Log"})
			default:
				buttons = append(buttons, button{"enter", "Log"}, button{"d", "Stop"}, button{"x", "Clear queue"})
			}
		case itemQueued:
			buttons = append(buttons, button{"d", "Remove"}, button{"x", "Clear queue"})
		case itemServer:
			if mode == serverOff {
				buttons = append(buttons, button{"enter", "Start server"})
			} else {
				buttons = append(buttons, button{"enter", "Stop server"})
			}
		case itemServing:
			if mode == serverOne {
				buttons = append(buttons, button{"enter", "Serve all"})
			} else {
				buttons = append(buttons, button{"enter", "Stop server"})
			}
		case itemCrawl:
			buttons = append(buttons, button{"enter", "Open"}, button{"d", "Delete"})
		}
	}
	// c and z (copying links) have no buttons: they're for people who look
	// for them (see help.go).
	return append(buttons, groupBreak, button{"s", "Settings"}, button{"q", "Quit"})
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

// homeTop renders the box for adding sites, which stays at the top of the
// screen while the list under it scrolls.
func (m model) homeTop() string {
	box := mark(zone{kind: zoneInput}, m.inputBox())
	if m.compact() {
		return box
	}
	return box + "\n"
}

// currentLines show the top of the queue: the crawl in progress (or the
// crawler being set up), or that nothing is being crawled.
func (m model) currentLines() []string {
	s := m.styles
	w := m.contentWidth()
	sel := m.hasCurrent() && m.isSelected(0)
	indent := func(text string) string { return truncate("    "+text, w) }
	var lines []string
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
	case len(m.status.Queue) == 0:
		lines = append(lines, "  "+s.mutedText.Render("Nothing is being crawled"))
	}
	return lines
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
	}
	return s.mutedText.Render(c.State)
}

// listRows renders the list: the queue, the web server and the finished
// crawls.
func (m model) listRows() []row {
	s := m.styles
	w := m.contentWidth()
	var rows []row
	add := func(text string, item int) { rows = append(rows, row{text: text, item: item}) }

	// The queue: the crawl in progress (or the crawler being set up), then
	// the sites waiting.
	q := m.status.Queue
	count := len(q)
	if m.status.Current != nil {
		count++
	}
	heading := s.heading.Render("Queue")
	if count > 0 {
		heading += s.mutedText.Render(fmt.Sprintf("  %d", count))
	}
	add(heading, -1)
	i := 0
	for _, l := range m.currentLines() {
		if m.hasCurrent() {
			add(mark(zone{zoneItem, 0}, l), 0)
		} else {
			add(l, -1)
		}
	}
	if m.hasCurrent() {
		i = 1
	}
	for _, j := range q {
		add(mark(zone{zoneItem, i}, m.itemLine(m.isSelected(i), s.text.Render(j.URL), "")), i)
		i++
	}
	add("", -1)

	// The web server, even with nothing for it to serve yet: it may be up
	// already, waiting for the first crawl.
	up := m.serverOn()
	add(mark(zone{zoneItem, i}, m.serverStatusLine(m.isSelected(i), up)), i)
	i++
	if up {
		for _, l := range m.servingLines(m.isSelected(i)) {
			add(mark(zone{zoneItem, i}, l), i)
		}
		i++
	}
	add("", -1)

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
		state := m.crawlState(c)
		if m.status.Server.ServingOnly(m.cfg, c.Folder) {
			state = s.accentText.Render("● serving")
		}
		left := s.mutedText.Render(padRight(when(c.Time), timeW)) + s.text.Render(c.Site)
		right := s.mutedText.Render(fmt.Sprintf("%9s", size)) + "  " + padRight(state, 11)
		add(mark(zone{zoneItem, i}, m.itemLine(m.isSelected(i), left, right)), i)
		i++
	}
	return rows
}

// serverLinks are the links to what the web server serves, as the list
// shows them: the list of archives, or the one archive and its zip file.
func (m model) serverLinks() []string {
	st := m.status.Server
	switch m.serverMode() {
	case serverAll:
		return []string{st.Home(m.cfg)}
	case serverOne:
		for _, c := range m.finishedCrawls() {
			if l, ok := st.Links(m.cfg, c); ok {
				return []string{l.Archive, l.Zip}
			}
		}
		// What it serves is gone, so it's about to stop by itself.
		return []string{st.Home(m.cfg)}
	}
	return nil
}

// passwordNote says that the server has a password, if it has, and whether
// that fits next to its status (or goes under its links).
func (m model) passwordNote() (string, bool) {
	if m.cfg.Get(config.ServerPassword) == "" {
		return "", false
	}
	note := "password protected · username " + config.ServerUsername
	return note, lipgloss.Width("Server status: up")+4+lipgloss.Width(note) <= m.contentWidth()
}

// serverStatusLine shows whether the web server is up, in the list. It's
// lined up with the headings of the list's other parts, so it has no room
// for the selection's marker: just its highlight.
func (m model) serverStatusLine(selected, up bool) string {
	s := m.styles
	w := m.contentWidth()
	status, right := s.mutedText.Render("down"), ""
	if up {
		status = s.okText.Render("up")
		if note, fits := m.passwordNote(); fits {
			right = s.faintText.Render(note)
		}
	}
	left := s.heading.Render("Server status: ") + status
	gap := strings.Repeat(" ", max(0, w-lipgloss.Width(left)-lipgloss.Width(right)))
	if selected {
		return s.selected.Bold(true).Render(ansi.Strip(left) + gap + ansi.Strip(right))
	}
	return left + gap + right
}

// servingLines show what the web server serves, in the list, with the links
// to it (and that it has a password, if that didn't fit next to its status).
func (m model) servingLines(selected bool) []string {
	s := m.styles
	w := m.contentWidth()
	head := s.text.Render("Serving all archives")
	if m.serverMode() == serverOne {
		head = s.text.Render("Serving ") + s.accentText.Render(m.servedName())
	}
	lines := []string{m.itemLine(selected, head, "")}
	const indent = "    "
	for i, link := range m.serverLinks() {
		label := "Link"
		if i == 1 {
			label = "Zip file"
		}
		url := truncate(s.link.Hyperlink(link).Render(link), w-len(indent)-linkLabelWidth)
		lines = append(lines, indent+s.text.Render(padRight(label, linkLabelWidth))+mark(zone{zoneLink, i}, url))
	}
	if note, fits := m.passwordNote(); note != "" && !fits {
		note = strings.ToUpper(note[:1]) + note[1:]
		lines = append(lines, truncate(indent+strings.Repeat(" ", linkLabelWidth)+s.faintText.Render(note), w))
	}
	return lines
}

// crawlState says how a finished crawl went, in a word or two.
func (m model) crawlState(c toolkit.Crawl) string {
	s := m.styles
	switch {
	case c.Incomplete && c.Result == "failed":
		return s.errText.Render("failed")
	case c.Incomplete:
		return s.warnText.Render("incomplete")
	case c.Result == "finished with errors":
		return s.warnText.Render("with errors")
	case !c.HasArchive:
		return s.faintText.Render("no archive")
	}
	return s.okText.Render("complete")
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
