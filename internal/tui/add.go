package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/toolkit"
)

// The box at the top of the home screen adds sites to the queue. It has the
// keyboard when the app opens. Enter adds what's in it to the queue, and esc
// (or ↓ from its last line) moves down to the top of the list below it; esc
// again, a, i or o (as in vim), or ↑ from the top of the list, moves back up.

const (
	inputPlaceholder = "Type or paste one or more URLs"
	inputHint        = "Click here or press esc to add sites"
)

func (m *model) focusInput() tea.Cmd {
	m.inputFocused = true
	return m.input.Focus()
}

// blurInput gives the keyboard to the list, starting from its top.
func (m *model) blurInput() {
	m.inputFocused = false
	m.input.Blur()
	m.atTop = true
	m.syncCursor()
}

func (m model) updateInput(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		return m.queueSites()
	case "esc":
		m.blurInput()
		return m, nil
	case "down":
		if m.inputOnLastLine() && len(m.items()) > 0 {
			m.blurInput()
			return m, nil
		}
	}
	return m.updateInputText(msg)
}

// inputOnLastLine reports whether the cursor is on the box's last line, so
// ↓ has nowhere left to go in it.
func (m model) inputOnLastLine() bool {
	li := m.input.LineInfo()
	return m.input.Line() >= m.input.LineCount()-1 && li.RowOffset >= li.Height-1
}

func (m model) updateInputText(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.parsed = toolkit.ParseURLs(m.input.Value())
	return m, cmd
}

func (m model) queueSites() (tea.Model, tea.Cmd) {
	m.parsed = toolkit.ParseURLs(m.input.Value())
	if len(m.parsed) == 0 {
		m.blurInput()
		return m, nil
	}
	for _, p := range m.parsed {
		if p.Err != nil {
			m.setFlash(p.Input+" "+p.Err.Error(), true)
			return m, nil
		}
	}
	m.reloadConfig()
	urls := m.parsed
	m.input.Reset()
	m.parsed = nil
	m.blurInput()
	// Let the next status refresh start the runner straight away.
	m.lastStart = time.Time{}
	return m, enqueue(m.cfg, urls)
}

// inputBox renders the box. Without the keyboard it's one line tall and
// shows the first URL typed in it but not added yet.
func (m model) inputBox() string {
	s := m.styles
	w := m.contentWidth()
	if m.inputFocused {
		return s.focusedBox.Width(w).Render(m.input.View())
	}
	text := s.faintText.Render(inputHint)
	if urls := strings.Fields(m.input.Value()); len(urls) > 0 {
		text = s.faintText.Render("Not added yet: ") + s.mutedText.Render(urls[0])
		if len(urls) > 1 {
			text += s.faintText.Render(fmt.Sprintf(" and %d more", len(urls)-1))
		}
	}
	return s.box.Width(w).Render(truncate(text, w-4))
}

// inputDetail sums up what's in the box for the footer: the sites enter
// will add, or what's wrong with them.
func (m model) inputDetail() string {
	s := m.styles
	var sites []string
	var bad []toolkit.ParsedURL
	for _, p := range m.parsed {
		if p.Err != nil {
			bad = append(bad, p)
		} else {
			site := strings.TrimPrefix(strings.TrimPrefix(p.URL, "https://"), "http://")
			sites = append(sites, strings.TrimSuffix(site, "/"))
		}
	}
	switch {
	case len(bad) > 0:
		text := s.errText.Render("✗ " + bad[0].Input + " " + bad[0].Err.Error())
		if len(bad) > 1 {
			text += s.mutedText.Render(fmt.Sprintf(" (and %d more)", len(bad)-1))
		}
		return text
	case len(sites) > 0:
		return s.okText.Render("✓ ") + s.text.Render(plural(len(sites), "site", "sites")+" to add: ") +
			s.mutedText.Render(strings.Join(sites, ", "))
	}
	return ""
}
