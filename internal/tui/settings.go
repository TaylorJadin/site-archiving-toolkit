package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
)

func (m model) updateSettings(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	setting := config.Settings[m.settingCursor]

	if m.editing {
		switch msg.String() {
		case "enter":
			m.editing = false
			m.editInput.Blur()
			return m, m.saveSetting(setting, m.editInput.Value())
		case "esc":
			m.editing = false
			m.editInput.Blur()
			return m, nil
		}
		var cmd tea.Cmd
		m.editInput, cmd = m.editInput.Update(msg)
		return m, cmd
	}

	switch msg.String() {
	case "esc", "s", "left", "h":
		m.closeSettings()
	case "q":
		return m, tea.Quit
	case "up", "k":
		m.settingCursor = max(0, m.settingCursor-1)
	case "down", "j":
		m.settingCursor = min(len(config.Settings)-1, m.settingCursor+1)
	case "enter", "space", "right", "l":
		return m.changeSetting()
	case "r":
		m.reloadConfig()
		if m.cfg.Get(setting.Key) != setting.Default {
			return m, m.saveSetting(setting, setting.Default)
		}
	case "u":
		if m.status.RunnerRunning || m.building {
			m.setFlash("Wait for crawling to finish (or stop it) before updating the crawler", true)
			return m, nil
		}
		m.confirm = &confirmation{
			prompt: "Download the newest Browsertrix Crawler? This can take a few minutes.",
			yes: func(m *model) tea.Cmd {
				m.goHome()
				m.cursor, m.selected = 0, "current"
				return m.startBuild(true, false)
			},
		}
	}
	return m, nil
}

// changeSetting turns the selected setting on or off, or starts editing it.
func (m model) changeSetting() (tea.Model, tea.Cmd) {
	setting := config.Settings[m.settingCursor]
	m.reloadConfig()
	if setting.Kind == config.KindBool {
		if m.cfg.Bool(setting.Key) {
			return m, m.saveSetting(setting, "false")
		}
		return m, m.saveSetting(setting, "true")
	}
	m.editing = true
	m.editInput.EchoMode = textinput.EchoNormal
	if setting.Kind == config.KindPassword {
		m.editInput.EchoMode = textinput.EchoPassword
	}
	m.editInput.SetValue(m.cfg.Get(setting.Key))
	m.editInput.CursorEnd()
	return m, m.editInput.Focus()
}

// clickSetting selects a setting, or changes it if it's already selected.
func (m model) clickSetting(i int) (tea.Model, tea.Cmd) {
	if m.editing {
		if i == m.settingCursor {
			return m, nil
		}
		m.editing = false
		m.editInput.Blur()
	}
	if i == m.settingCursor {
		return m.changeSetting()
	}
	m.settingCursor = min(max(i, 0), len(config.Settings)-1)
	return m, nil
}

// saveSetting saves a setting. If it changes how the web server runs, the
// server is restarted to use it.
func (m *model) saveSetting(s config.Setting, value string) tea.Cmd {
	saved := "Saved " + s.Label
	if s.Kind == config.KindPassword && m.cfg.Get(s.Key) != "" && strings.TrimSpace(value) == "" {
		saved = "Removed " + s.Label
	}
	if err := m.cfg.Set(s.Key, value); err != nil {
		m.setFlash(err.Error(), true)
		return nil
	}
	note := ""
	switch s.Key {
	case config.ServerPassword:
		if m.serverOn() {
			done := saved + ". The server asks for it now"
			if m.cfg.Get(s.Key) == "" {
				done = saved + ". The server doesn't ask for one now"
			}
			m.busy = "Updating the server"
			return restartServer(m.ctx, m.cfg, done)
		}
	case config.ServerPort, config.CrawlsDir, config.ServerURL, config.ServerHTTPS:
		if m.serverOn() {
			m.busy = "Updating the server"
			return restartServer(m.ctx, m.cfg, saved+". The server uses it now")
		}
	case config.ListTitle, config.ListZipButtons, config.ListCount, config.ListSizes, config.ListDates:
		if m.status.Server.ServingAll(m.cfg) {
			m.busy = "Updating the server"
			return restartServer(m.ctx, m.cfg, saved+". Open pages show it in a moment")
		}
	case config.BrowsertrixImage:
		note = ". The crawler will be rebuilt before the next crawl"
	default:
		if m.status.RunnerRunning || len(m.status.Queue) > 0 {
			note = ". Sites that were already queued keep the old settings"
		}
	}
	m.setFlash(saved+note, false)
	return nil
}

// settingLabelWidth is the width of the settings' label column: the longest
// label and a gap.
func settingLabelWidth() int {
	w := 0
	for _, s := range config.Settings {
		w = max(w, lipgloss.Width(s.Label))
	}
	return w + 4
}

func (m model) viewSettings(height int) string {
	s := m.styles
	w := m.contentWidth()
	labelW := settingLabelWidth()
	valueW := max(10, w-labelW-2)

	// Where the settings are saved, with the app's version on the right, or
	// under it if they don't both fit.
	const saved = "Saved in "
	path := s.mutedText.Render(saved + truncateStart(m.cfg.Path, w-len(saved)))
	version := s.faintText.Render("Toolkit version " + m.version)
	lines := []string{path, truncate(version, w), ""}
	if gap := w - lipgloss.Width(path) - lipgloss.Width(version); gap >= 2 {
		lines = []string{path + strings.Repeat(" ", gap) + version, ""}
	}
	// The settings, section by section. cursorRow is the selected one's row.
	var rows []string
	cursorRow := 0
	for i, setting := range config.Settings {
		if i == 0 || setting.Section != config.Settings[i-1].Section {
			if i > 0 {
				rows = append(rows, "")
			}
			rows = append(rows, truncate(s.heading.Render(setting.Section), w))
		}
		if i == m.settingCursor {
			cursorRow = len(rows)
		}
		value := m.cfg.Get(setting.Key)
		var valueStr string
		switch {
		case i == m.settingCursor && m.editing:
			valueStr = m.editInput.View()
		case setting.Kind == config.KindBool:
			if m.cfg.Bool(setting.Key) {
				valueStr = s.okText.Render("● on")
			} else {
				valueStr = s.faintText.Render("○ off")
			}
		case setting.Kind == config.KindURL && value == "":
			valueStr = s.faintText.Render(m.cfg.ServerURL())
		case setting.Kind == config.KindPassword && value == "":
			valueStr = s.faintText.Render("○ none")
		case setting.Kind == config.KindPassword:
			valueStr = s.okText.Render("● set")
		case value == "":
			valueStr = s.faintText.Render("(empty)")
		default:
			valueStr = s.text.Render(truncate(value, valueW))
		}
		if value != setting.Default && !(i == m.settingCursor && m.editing) {
			valueStr += s.faintText.Render("  (changed)")
		}
		row := s.text.Render(padRight(setting.Label, labelW)) + valueStr
		if i == m.settingCursor && m.editing {
			// The highlight would hide the text box's cursor.
			rows = append(rows, truncate("▸ "+row, w))
		} else {
			rows = append(rows, mark(zone{zoneSetting, i}, m.itemLine(i == m.settingCursor, row, "")))
		}
	}
	setting := config.Settings[m.settingCursor]
	def := setting.Default
	switch {
	case def == "" && setting.Kind == config.KindPassword:
		def = "none"
	case def == "":
		def = "empty"
	case setting.Kind == config.KindBool:
		def = "off"
		if b, _ := config.ParseBool(setting.Default); b {
			def = "on"
		}
	}
	help := strings.Join([]string{"", s.rule.Render(strings.Repeat("─", w)),
		s.text.Width(w).Render(strings.ReplaceAll(setting.Help, " (true or false)", "")),
		s.faintText.Width(w).Render("Default: " + def)}, "\n")

	// In a short window, scroll the settings so the selected one shows, and
	// its help stays under them.
	room := max(1, height-len(lines)-lipgloss.Height(help))
	start := 0
	if len(rows) > room {
		start = min(max(0, cursorRow-room+1), len(rows)-room)
	}
	lines = append(lines, rows[start:min(len(rows), start+room)]...)
	return lipgloss.NewStyle().MaxHeight(height).Render(strings.Join(append(lines, help), "\n"))
}
