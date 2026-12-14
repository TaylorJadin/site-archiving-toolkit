// Package tui is the interactive terminal app.
package tui

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/toolkit"
)

// screen is what fills the space between the header and the footer.
type screen int

const (
	screenHome     screen = iota // the box for adding sites, the crawl in progress, the queue and finished crawls
	screenLog                    // one crawl, with its log (or the crawler build's log)
	screenSettings               // the settings in the .env file
)

// confirmation is a yes/no question shown with the buttons.
type confirmation struct {
	prompt string
	yes    func(m *model) tea.Cmd
}

type model struct {
	cfg     *config.Config
	version string
	ctx     context.Context

	width, height int
	styles        styles
	screen        screen
	spinner       spinner.Model
	help          bool // the keyboard shortcuts are showing (see help.go)
	helpOffset    int  // how far they're scrolled

	// Docker
	dockerChecked bool
	dockerErr     error

	// Crawl status, refreshed every second.
	status     toolkit.Status
	refreshing bool
	lastCrawl  string // ID of the crawl in progress at the previous refresh

	// Starting the runner, and building its image.
	starting        bool
	lastStart       time.Time
	building        bool
	buildLines      []string
	buildErr        error
	buildCh         chan buildEvent
	startAfterBuild bool

	// The box for adding sites, at the top of the home screen.
	input        textarea.Model
	inputFocused bool // the box has the keyboard, rather than the list below it
	atTop        bool // keep the top of the list selected (see syncCursor)
	parsed       []toolkit.ParsedURL

	// Home screen: one list of the crawl in progress, the sites waiting in the
	// queue and the finished crawls.
	crawls    []toolkit.Crawl
	crawlsErr error
	sizes     map[string]int64
	sizing    bool
	cursor    int
	selected  string // key of the selected item, so the selection follows it as the list changes
	offset    int    // first visible row of the part of the list that scrolls

	// Log screen
	logView    viewport.Model
	logFor     logTarget
	logLines   []logLine
	logFound   bool
	logLoading bool

	// Settings screen
	settingsFrom  screen // the screen to go back to
	settingCursor int
	editing       bool
	editInput     textinput.Model

	// Buttons and the message line under them
	confirm  *confirmation
	busy     string
	flash    string
	flashErr bool
	flashAt  time.Time
}

type logLine struct {
	text  string
	level toolkit.LogLevel
}

// Run starts the app and blocks until it is closed.
func Run(cfg *config.Config, version string, created bool) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	m := newModel(ctx, cfg, version)
	if created {
		m.setFlash(fmt.Sprintf("Created %s with the default settings", cfg.Path), false)
	}
	final, err := tea.NewProgram(m, tea.WithContext(ctx)).Run()
	if err != nil {
		return err
	}
	if fm, ok := final.(model); ok && (fm.status.RunnerRunning || len(fm.status.Queue) > 0) {
		fmt.Println("Crawling continues in the background. Run site-archiving-toolkit again to check on it.")
	}
	return nil
}

func newModel(ctx context.Context, cfg *config.Config, version string) model {
	ta := textarea.New()
	ta.Placeholder = inputPlaceholder
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	// The box grows with what's typed in it, up to MaxHeight lines (fewer in
	// a short window; see the WindowSizeMsg case).
	ta.DynamicHeight = true
	ta.MinHeight = 1
	ta.MaxHeight = 5
	ta.MaxContentHeight = 100000
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("shift+enter", "alt+enter", "ctrl+j"))
	ta.SetVirtualCursor(true)

	ti := textinput.New()
	ti.Prompt = ""

	m := model{
		cfg:       cfg,
		version:   version,
		ctx:       ctx,
		screen:    screenHome,
		styles:    newStyles(true),
		spinner:   spinner.New(spinner.WithSpinner(spinner.MiniDot)),
		input:     ta,
		editInput: ti,
		logView:   viewport.New(),
		sizes:     map[string]int64{},
	}
	m.applyStyles(true)
	m.focusInput()
	return m
}

func (m *model) applyStyles(dark bool) {
	m.styles = newStyles(dark)
	ts := textarea.DefaultStyles(dark)
	ts.Focused.CursorLine = lipgloss.NewStyle()
	ts.Focused.Placeholder = m.styles.faintText
	ts.Blurred.Placeholder = m.styles.faintText
	m.input.SetStyles(ts)
	m.spinner.Style = m.styles.accentText
}

func (m model) Init() tea.Cmd {
	return tea.Batch(
		tea.RequestBackgroundColor,
		checkDocker(m.ctx),
		m.spinner.Tick,
		m.input.Focus(),
		tick(),
	)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		m.applyStyles(msg.IsDark())
		m.syncLogView()
		return m, nil

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		// Leave most of a short window for the list below the box.
		m.input.MaxHeight = min(5, max(1, (m.bodyHeight()-10)/2))
		m.input.SetWidth(max(20, m.contentWidth()-4))
		m.editInput.SetWidth(max(10, m.contentWidth()-settingLabelWidth()-4))
		m.syncLogView()
		m.scrollToCursor()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case tickMsg:
		cmds := []tea.Cmd{tick()}
		if !m.flashAt.IsZero() && time.Since(m.flashAt) > m.flashDuration() {
			m.flash, m.flashAt = "", time.Time{}
		}
		switch {
		case m.dockerErr != nil || !m.dockerChecked:
			if time.Now().Second()%3 == 0 {
				cmds = append(cmds, checkDocker(m.ctx))
			}
		case !m.refreshing:
			m.refreshing = true
			cmds = append(cmds, refresh(m.ctx, m.cfg))
		}
		// Keep the log on screen up to date while the crawl writes to it.
		if m.screen == screenLog && !m.logFor.build && !m.logLoading {
			m.logLoading = true
			cmds = append(cmds, loadLog(m.cfg, m.logFor.id))
		}
		return m, tea.Batch(cmds...)

	case dockerMsg:
		wasOK := m.dockerChecked && m.dockerErr == nil
		m.dockerChecked = true
		m.dockerErr = msg.err
		if m.dockerErr == nil && !wasOK {
			m.refreshing = true
			return m, tea.Batch(refresh(m.ctx, m.cfg), loadCrawls(m.cfg))
		}
		return m, nil

	case statusMsg:
		return m.handleStatus(msg)

	case startedMsg:
		m.starting = false
		if msg.needBuild {
			return m, m.startBuild(false, true)
		}
		if msg.err != nil {
			m.setFlash(msg.err.Error(), true)
		}
		return m, nil

	case buildMsg:
		return m.handleBuild(msg)

	case crawlsMsg:
		m.crawls, m.crawlsErr = msg.crawls, msg.err
		m.syncCursor()
		cmds := []tea.Cmd{m.sizeCrawls()}
		if m.serverOn() {
			// Crawls have finished or gone: the server's list should show it.
			cmds = append(cmds, refreshServer(m.ctx, m.cfg))
		}
		return m, tea.Batch(cmds...)

	case serverRefreshedMsg:
		switch {
		case msg.err != nil:
			m.setFlash(msg.err.Error(), true)
		case msg.stopped:
			m.status.Server = toolkit.ServerState{}
			m.setFlash("Stopped the server: the archive it was serving is gone", false)
			// The server's link has gone from the list.
			m.scrollToCursor()
			m.syncLogView()
		}
		return m, nil

	case sizesMsg:
		m.sizing = false
		for k, v := range msg {
			m.sizes[k] = v
		}
		return m, nil

	case logMsg:
		m.logLoading = false
		if m.screen == screenLog && !m.logFor.build && msg.id == m.logFor.id {
			m.logLines, m.logFound = msg.lines, msg.found
			m.syncLogView()
		}
		return m, nil

	case doneMsg:
		m.busy = ""
		if msg.server != nil {
			// The server's link in the list may have come or gone.
			m.status.Server = *msg.server
			m.scrollToCursor()
			m.syncLogView()
		}
		if msg.err != nil {
			m.setFlash(msg.err.Error(), true)
		} else if msg.text != "" {
			m.setFlash(msg.text, false)
		}
		var cmds []tea.Cmd
		if msg.reloadCrawls {
			cmds = append(cmds, loadCrawls(m.cfg))
		}
		if !m.refreshing {
			m.refreshing = true
			cmds = append(cmds, refresh(m.ctx, m.cfg))
		}
		return m, tea.Batch(cmds...)

	case tea.PasteMsg:
		// Pasting on the home screen always goes into the box.
		if m.screen == screenHome && m.confirm == nil && m.dockerChecked && m.dockerErr == nil {
			focus := m.focusInput()
			next, cmd := m.updateInputText(msg)
			return next, tea.Batch(focus, cmd)
		}
		if m.screen == screenSettings && m.editing {
			var cmd tea.Cmd
			m.editInput, cmd = m.editInput.Update(msg)
			return m, cmd
		}
		return m, nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)

	case clickMsg:
		return m.handleClick(msg)

	case tea.MouseWheelMsg:
		return m.handleWheel(msg)

	case tea.MouseMsg:
		// Clicks arrive as clickMsgs (see onMouse).
		return m, nil
	}

	// Anything else (cursor blinks and so on) goes to the focused input.
	var cmds []tea.Cmd
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	cmds = append(cmds, cmd)
	if m.editing {
		m.editInput, cmd = m.editInput.Update(msg)
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

func (m model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	if m.help {
		return m.updateHelp(k)
	}
	if k == "?" && m.canShowHelp() {
		m.help, m.helpOffset = true, 0
		return m, nil
	}

	if m.confirm != nil {
		switch k {
		case "y", "Y":
			c := m.confirm
			m.confirm = nil
			cmd := c.yes(&m)
			return m, cmd
		case "n", "N", "esc", "q":
			m.confirm = nil
		}
		return m, nil
	}

	if !m.dockerChecked || m.dockerErr != nil {
		switch k {
		case "q", "esc":
			return m, tea.Quit
		case "r":
			return m, checkDocker(m.ctx)
		}
		return m, nil
	}

	if m.busy != "" && m.changesThings(k) {
		// One thing at a time: the message line says what's going on.
		return m, nil
	}

	switch {
	case m.screen == screenHome && m.inputFocused:
		return m.updateInput(msg)
	case m.screen == screenLog:
		return m.updateLog(msg)
	case m.screen == screenSettings:
		return m.updateSettings(msg)
	}
	return m.updateHome(msg)
}

// changesThings reports whether a key starts something that has to wait
// until what the app is busy with (starting the server, say) is done.
func (m model) changesThings(k string) bool {
	switch {
	case m.screen == screenHome && m.inputFocused:
		return false
	case m.screen == screenSettings && m.editing:
		return k == "enter" // saving can restart the server
	case m.screen == screenSettings:
		return k == "r" || k == "u"
	}
	switch k {
	case "d", "delete", "backspace", "r", "x":
		return true
	}
	return false
}

// handleClick acts on a click on a button or a part of the screen.
func (m model) handleClick(c clickMsg) (tea.Model, tea.Cmd) {
	if c.kind == zoneButton {
		return m.handleKey(keyPress(c.key))
	}
	if m.confirm != nil || !m.dockerChecked || m.dockerErr != nil {
		return m, nil
	}
	if c.kind == zoneCrumb {
		return m.clickCrumb(c.idx)
	}
	if m.busy != "" {
		return m, nil
	}
	switch {
	case c.kind == zoneLink && c.key != "":
		return m, openLink(c.key)
	case m.screen == screenHome && c.kind == zoneInput:
		return m, m.focusInput()
	case m.screen == screenHome && c.kind == zoneItem:
		return m.clickItem(c.key)
	case m.screen == screenSettings && c.kind == zoneSetting:
		return m.clickSetting(c.idx)
	}
	return m, nil
}

// clickCrumb goes where a breadcrumb in the header leads.
func (m model) clickCrumb(to int) (tea.Model, tea.Cmd) {
	if to == crumbHome {
		m.help = false
	}
	switch {
	case to == crumbHome && m.screen != screenHome:
		m.goHome()
	case to == crumbCrawl && m.screen == screenSettings:
		m.closeSettings()
	}
	return m, nil
}

// handleWheel scrolls the list, the log or the settings.
func (m model) handleWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if m.confirm != nil || !m.dockerChecked || m.dockerErr != nil {
		return m, nil
	}
	delta := 0
	switch msg.Button {
	case tea.MouseWheelUp:
		delta = -1
	case tea.MouseWheelDown:
		delta = 1
	default:
		return m, nil
	}
	if m.help {
		return m.updateHelp(map[int]string{-1: "up", 1: "down"}[delta])
	}
	switch m.screen {
	case screenLog:
		var cmd tea.Cmd
		m.logView, cmd = m.logView.Update(msg)
		return m, cmd
	case screenSettings:
		if !m.editing {
			m.settingCursor = min(max(m.settingCursor+delta, 0), len(config.Settings)-1)
		}
		return m, nil
	}
	if m.inputFocused {
		if delta < 0 || len(m.items()) == 0 {
			return m, nil
		}
		m.blurInput()
		return m, nil
	}
	if delta < 0 && m.cursor == 0 {
		return m, nil
	}
	m.moveCursor(delta)
	return m, nil
}

// goHome closes the log or settings screen.
func (m *model) goHome() {
	m.screen = screenHome
	m.editing = false
	m.editInput.Blur()
	m.syncCursor()
}

// openSettings shows the settings, from the home or a crawl's screen.
func (m *model) openSettings() {
	m.reloadConfig()
	m.settingsFrom = m.screen
	m.screen = screenSettings
}

// closeSettings goes back to the screen the settings were opened from.
func (m *model) closeSettings() {
	if m.settingsFrom == screenLog {
		m.editing = false
		m.editInput.Blur()
		m.screen = screenLog
		m.syncLogView()
		return
	}
	m.goHome()
}

// reloadConfig picks up changes made to the .env file outside the app.
func (m *model) reloadConfig() {
	if cfg, _, err := config.Load(m.cfg.Dir); err == nil {
		m.cfg = cfg
	} else {
		m.setFlash("Couldn't read "+m.cfg.Path+": "+err.Error(), true)
	}
}

func (m model) handleStatus(msg statusMsg) (tea.Model, tea.Cmd) {
	m.refreshing = false
	if msg.err != nil {
		// Usually Docker went away, which checkDocker will show.
		m.setFlash("Couldn't check on crawling: "+msg.err.Error(), true)
		return m, checkDocker(m.ctx)
	}
	prev := m.status
	m.status = msg.status

	var cmds []tea.Cmd

	// The server was started before the app was, or outside it: crawls may
	// have finished since it last updated its list.
	if m.serverOn() && !prev.Server.RunningFor(m.cfg) {
		cmds = append(cmds, refreshServer(m.ctx, m.cfg))
	}

	// A crawl started or finished: refresh the list of crawls.
	crawl := ""
	if m.status.Current != nil {
		crawl = m.status.Current.ID
	}
	if crawl != m.lastCrawl || len(prev.History) != len(m.status.History) {
		m.lastCrawl = crawl
		cmds = append(cmds, loadCrawls(m.cfg))
		if len(prev.History) > 0 && len(m.status.History) > 0 && prev.History[0] != m.status.History[0] {
			h := m.status.History[0]
			m.setFlash(fmt.Sprintf("Finished %s: %s", h.URL, h.Result), h.Result == "failed")
		}
	}
	m.syncCursor()

	// Start crawling if sites are waiting and nothing is running. This also
	// resumes a queue left over from last time (after a restart, say).
	if !m.status.RunnerRunning && len(m.status.Queue) > 0 && !m.starting && !m.building &&
		m.buildErr == nil && time.Since(m.lastStart) > 10*time.Second {
		cmds = append(cmds, m.startRunner())
	}
	return m, tea.Batch(cmds...)
}

func (m *model) startRunner() tea.Cmd {
	m.starting = true
	m.lastStart = time.Now()
	return startRunner(m.ctx, m.cfg)
}

func (m *model) startBuild(update, thenStart bool) tea.Cmd {
	m.building = true
	m.buildErr = nil
	m.buildLines = nil
	m.startAfterBuild = thenStart
	m.buildCh = make(chan buildEvent, 256)
	m.syncCursor()
	m.syncLogView()
	return runBuild(m.ctx, m.cfg, update, m.buildCh)
}

func (m model) handleBuild(msg buildMsg) (tea.Model, tea.Cmd) {
	if !msg.done {
		m.buildLines = append(m.buildLines, msg.line)
		if len(m.buildLines) > 500 {
			m.buildLines = m.buildLines[len(m.buildLines)-500:]
		}
		m.syncLogView()
		return m, waitBuild(m.buildCh)
	}
	m.building = false
	m.buildCh = nil
	if msg.err != nil {
		m.buildErr = msg.err
		// Select the error, so enter shows what went wrong.
		m.selected = "current"
		m.syncCursor()
		m.setFlash("Couldn't get the crawler ready", true)
		m.syncLogView()
		return m, nil
	}
	m.syncCursor()
	m.syncLogView()
	if m.startAfterBuild {
		return m, m.startRunner()
	}
	m.setFlash("The crawler is up to date", false)
	return m, nil
}

func (m *model) setFlash(text string, isErr bool) {
	if r, size := utf8.DecodeRuneInString(text); size > 0 {
		// Errors are usually written in lower case.
		text = string(unicode.ToUpper(r)) + text[size:]
	}
	m.flash, m.flashErr, m.flashAt = text, isErr, time.Now()
}

func (m model) flashDuration() time.Duration {
	if m.flashErr {
		return 12 * time.Second
	}
	return 6 * time.Second
}

// serverOn reports whether the web server is running for this folder.
func (m model) serverOn() bool {
	return m.status.Server.RunningFor(m.cfg)
}

// servedName is the name of the one archive the server serves.
func (m model) servedName() string {
	folder := m.status.Server.Folder
	for _, c := range m.crawls {
		if c.Folder == folder {
			return c.Site
		}
	}
	return folder
}

// shownLinks are the links on screen, by the index of their zone.
func (m model) shownLinks() []string {
	switch m.screen {
	case screenHome:
		return m.serverLinks()
	case screenLog:
		if l, ok := m.viewedLinks(); ok {
			return []string{l.Archive, l.Zip}
		}
	}
	return nil
}

// contentWidth is the usable width inside the app's side margins.
func (m model) contentWidth() int {
	return max(0, m.width-4)
}

// bodyHeight is the height under the header.
func (m model) bodyHeight() int {
	return max(0, m.height-m.headerHeight())
}

// headerHeight is the height of the header: a blank line, the app's name,
// the rule, the buttons (on one row or more) and the message line.
func (m model) headerHeight() int {
	return 4 + len(m.buttonRowsNow())
}

// buttonRowsNow lays out the buttons for what's on screen, keeping room for
// as many rows as the screen's other buttons would take (see
// buttonVariants).
func (m model) buttonRowsNow() []string {
	w := m.contentWidth()
	lead := ""
	if m.confirm != nil {
		lead = m.confirm.prompt
	}
	rows := m.buttonRows(w, lead, m.buttons())
	for _, v := range m.buttonVariants() {
		for n := len(m.buttonRows(w, "", v)); len(rows) < n; {
			rows = append(rows, "")
		}
	}
	return rows
}

// buttonVariants are the other buttons the screen can show as the selection
// or the server changes. The header keeps room for the most rows any of them
// take, so the screen under it doesn't jump around.
func (m model) buttonVariants() [][]button {
	if m.help || !m.dockerChecked || m.dockerErr != nil {
		return nil
	}
	switch m.screen {
	case screenLog:
		if c, ok := m.viewedCrawl(); ok && canServe(c) {
			return [][]button{servableButtons("Serve archive"), servableButtons("Serve only this"), servableButtons("Stop server")}
		}
	case screenSettings:
		return [][]button{
			{{"esc", "Back"}, {"enter", "Change"}, {"r", "Reset"}, groupBreak, {"u", "Update crawler"}, {"q", "Quit"}},
			{{"esc", "Cancel"}, {"enter", "Save"}, {"ctrl+c", "Quit"}},
		}
	case screenHome:
		v := [][]button{m.boxButtons()}
		for _, kind := range []itemKind{itemCurrent, itemQueued, itemServer, itemServing, itemCrawl} {
			for _, mode := range []serverMode{serverOff, serverAll, serverOne} {
				v = append(v, m.listButtons(item{kind: kind}, true, mode))
			}
		}
		return v
	}
	return nil
}

func (m model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.WindowTitle = "Site Archiving Toolkit"
	if m.width == 0 {
		return v
	}
	content, areas := findZones(m.render())
	v.SetContent(content)
	v.MouseMode = tea.MouseModeCellMotion
	v.OnMouse = m.onMouse(areas)

	if c := m.status.Current; c != nil && c.Stats != nil && c.Stats.Total > 0 {
		v.ProgressBar = tea.NewProgressBar(tea.ProgressBarDefault, c.Stats.Crawled*100/c.Stats.Total)
	} else if m.status.RunnerRunning || m.building {
		v.ProgressBar = tea.NewProgressBar(tea.ProgressBarIndeterminate, 0)
	}
	return v
}

// render draws the whole screen, with the markers for clickable parts still
// in it (see findZones).
func (m model) render() string {
	if m.width < 50 || m.height < 15 {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			m.styles.mutedText.Render("Make the window a bit bigger"))
	}

	bodyHeight := m.bodyHeight()
	var body string
	switch {
	case !m.dockerChecked:
		body = lipgloss.Place(m.contentWidth(), bodyHeight, lipgloss.Center, lipgloss.Center,
			m.spinner.View()+" Checking Docker…")
	case m.dockerErr != nil:
		body = m.viewDockerError(bodyHeight)
	case m.help:
		body = m.viewHelp(bodyHeight)
	default:
		switch m.screen {
		case screenLog:
			body = m.viewLog(bodyHeight)
		case screenSettings:
			body = m.viewSettings(bodyHeight)
		default:
			body = m.viewHome(bodyHeight)
		}
	}
	body = lipgloss.NewStyle().Width(m.contentWidth()).Height(bodyHeight).MaxHeight(bodyHeight).Render(body)

	content := lipgloss.JoinVertical(lipgloss.Left, m.viewHeader(), body)
	return lipgloss.NewStyle().Padding(0, 2).Render(content)
}

func (m model) viewHeader() string {
	s := m.styles
	w := m.contentWidth()

	// The web server's status is on the home screen's list, not up here.
	var rightStr string
	if m.dockerErr != nil {
		rightStr = s.errText.Render("● Docker unavailable")
	}
	left := m.breadcrumbs(w - 2 - lipgloss.Width(rightStr))
	right := truncate(rightStr, max(0, w-lipgloss.Width(left)-2))
	top := left + strings.Repeat(" ", max(2, w-lipgloss.Width(left)-lipgloss.Width(right))) + right
	lines := []string{"", truncate(top, w), s.rule.Render(strings.Repeat("─", w))}
	lines = append(lines, m.buttonRowsNow()...)
	return strings.Join(append(lines, truncate(m.message(), w)), "\n")
}

// Where clicks on the header's breadcrumbs go.
const (
	crumbHome  = iota // the home screen
	crumbCrawl        // the crawl's screen (from its settings)
	crumbHere         // nowhere: it's the screen that's showing
)

// crumb is a part of the header's breadcrumbs, which show where the screen
// is: the app's name, then the screens under it.
type crumb struct {
	label  string
	detail string // which one, after the label (the crawl's site, say)
	to     int    // where clicking it goes
}

func (m model) crumbs() []crumb {
	crumbs := []crumb{{label: "Site Archiving Toolkit", to: crumbHome}}
	if !m.dockerChecked || m.dockerErr != nil {
		return crumbs
	}
	if m.help {
		return append(crumbs, crumb{label: "Keyboard shortcuts", to: crumbHere})
	}
	crawl := crumb{label: "Crawl", detail: toolkit.SiteName(m.logFor.title), to: crumbCrawl}
	if m.logFor.build {
		crawl = crumb{label: "Crawler setup", to: crumbCrawl}
	}
	switch m.screen {
	case screenLog:
		crawl.to = crumbHere
		crumbs = append(crumbs, crawl)
	case screenSettings:
		if m.settingsFrom == screenLog {
			crumbs = append(crumbs, crawl)
		}
		crumbs = append(crumbs, crumb{label: "Settings", to: crumbHere})
	}
	return crumbs
}

// breadcrumbs renders the crumbs in at most width cells if they fit: in
// full, then with the crawl's site cut short or left out, then with just
// the app's name and the screen's.
func (m model) breadcrumbs(width int) string {
	s := m.styles
	crumbs := m.crumbs()
	render := func(crumbs []crumb, detailW int) string {
		var b strings.Builder
		for i, c := range crumbs {
			text := s.title.Render(c.label)
			if i > 0 {
				b.WriteString(s.mutedText.Render("  ›  "))
				text = s.heading.Render(c.label)
			}
			if c.detail != "" && detailW != 0 {
				d := c.detail
				if detailW > 0 {
					d = truncate(d, detailW)
				}
				text += " " + s.text.Render(d)
			}
			b.WriteString(mark(zone{zoneCrumb, c.to}, text))
		}
		return b.String()
	}
	if full := render(crumbs, -1); lipgloss.Width(full) <= width {
		return full
	}
	bare := render(crumbs, 0)
	if room := width - lipgloss.Width(bare) - 1; room >= 6 {
		return render(crumbs, room)
	}
	if lipgloss.Width(bare) <= width {
		return bare
	}
	if last := crumbs[len(crumbs)-1]; len(crumbs) > 2 {
		if short := render([]crumb{crumbs[0], last}, 0); lipgloss.Width(short) <= width {
			return short
		}
	}
	return render(crumbs[:1], 0)
}

// message is the line under the buttons: what the app is doing, what it
// just did, or what's typed in the box for adding sites.
func (m model) message() string {
	s := m.styles
	switch {
	case m.busy != "":
		return m.spinner.View() + " " + s.text.Render(m.busy+"…")
	case m.flash != "" && m.flashErr:
		return s.flashErr.Render("✗ " + m.flash)
	case m.flash != "":
		return s.flashOK.Render("✓ " + m.flash)
	case m.screen == screenHome && m.inputFocused && m.dockerChecked && m.dockerErr == nil:
		return m.inputDetail()
	}
	return ""
}

// buttons lists what can be done right now. esc and enter go at the left
// (see buttonRows); the rest go at the right in this order, ending with
// settings and quit.
func (m model) buttons() []button {
	if m.help {
		return []button{{"esc", "Close"}, {"q", "Quit"}}
	}
	if m.confirm != nil {
		return []button{{"y", "Yes"}, {"n", "No"}}
	}
	if !m.dockerChecked || m.dockerErr != nil {
		return []button{{"r", "Retry"}, {"q", "Quit"}}
	}
	switch m.screen {
	case screenLog:
		return m.logButtons()
	case screenSettings:
		// Both are in buttonVariants too.
		if m.editing {
			// Keys type into the setting, so quitting takes ctrl+c.
			return []button{{"esc", "Cancel"}, {"enter", "Save"}, {"ctrl+c", "Quit"}}
		}
		return []button{{"esc", "Back"}, {"enter", "Change"}, {"r", "Reset"}, groupBreak, {"u", "Update crawler"}, {"q", "Quit"}}
	}
	return m.homeButtons()
}

func (m model) viewDockerError(height int) string {
	s := m.styles
	w := min(m.contentWidth(), 80)
	msg := lipgloss.JoinVertical(lipgloss.Left,
		s.errText.Bold(true).Render("Docker isn't available"),
		"",
		s.text.Width(w-4).Render(m.dockerErr.Error()),
		"",
		s.mutedText.Render(m.spinner.View()+" Checking again every few seconds…"),
	)
	return lipgloss.Place(m.contentWidth(), height, lipgloss.Center, lipgloss.Center, s.box.Width(w).Render(msg))
}
