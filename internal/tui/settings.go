package tui

import (
	"strings"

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
			m.saveSetting(setting, m.editInput.Value())
			return m, nil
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
	case "esc", "q", ",":
		m.goHome()
	case "up", "k":
		m.settingCursor = max(0, m.settingCursor-1)
	case "down", "j":
		m.settingCursor = min(len(config.Settings)-1, m.settingCursor+1)
	case "enter", "space":
		m.reloadConfig()
		if setting.Kind == config.KindBool {
			if m.cfg.Bool(setting.Key) {
				m.saveSetting(setting, "false")
			} else {
				m.saveSetting(setting, "true")
			}
			return m, nil
		}
		m.editing = true
		m.editInput.SetValue(m.cfg.Get(setting.Key))
		m.editInput.CursorEnd()
		return m, m.editInput.Focus()
	case "r":
		m.reloadConfig()
		if m.cfg.Get(setting.Key) != setting.Default {
			m.saveSetting(setting, setting.Default)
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

func (m *model) saveSetting(s config.Setting, value string) {
	if err := m.cfg.Set(s.Key, value); err != nil {
		m.setFlash(err.Error(), true)
		return
	}
	note := ""
	switch s.Key {
	case config.ServerPort, config.CrawlsDir:
		if m.status.Server.Running {
			note = ". Restart the preview server to use it (esc, then s twice)"
		}
	case config.BrowsertrixImage:
		note = ". The crawler will be rebuilt before the next crawl"
	default:
		if m.status.RunnerRunning || len(m.status.Queue) > 0 {
			note = ". Sites that were already queued keep the old settings"
		}
	}
	m.setFlash("Saved "+s.Label+note, false)
}

func (m model) viewSettings(height int) string {
	s := m.styles
	w := m.contentWidth()
	const labelW = 28
	valueW := max(10, w-labelW-2)

	lines := []string{
		"",
		truncate(s.mutedText.Render("Saved in "+m.cfg.Path), w),
		"",
	}
	var rows []string
	for i, setting := range config.Settings {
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
			rows = append(rows, m.itemLine(i == m.settingCursor, row, ""))
		}
	}
	// In a short window, scroll the settings so the selected one shows.
	room := max(1, height-len(lines))
	start := 0
	if len(rows) > room {
		start = min(max(0, m.settingCursor-room+1), len(rows)-room)
	}
	lines = append(lines, rows[start:min(len(rows), start+room)]...)

	setting := config.Settings[m.settingCursor]
	def := setting.Default
	if setting.Kind == config.KindBool {
		def = "off"
		if b, _ := config.ParseBool(setting.Default); b {
			def = "on"
		}
	}
	lines = append(lines, "", s.rule.Render(strings.Repeat("─", w)),
		s.text.Width(w).Render(strings.ReplaceAll(setting.Help, " (true or false)", "")),
		s.faintText.Width(w).Render("Default: "+def))
	return lipgloss.NewStyle().MaxHeight(height).Render(strings.Join(lines, "\n"))
}
