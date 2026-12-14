package tui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Mouse support. While the view is built, the parts of the screen that can be
// clicked are wrapped in invisible markers (escape sequences that take up no
// space). View then finds where each one ended up, removes the markers and
// gives Bubble Tea a function that turns a click into a clickMsg for whatever
// was under the mouse at the time.

type zoneKind int

const (
	zoneItem    zoneKind = iota + 1 // a row of the home screen's list; idx is its index in items()
	zoneInput                       // the box for adding sites
	zoneButton                      // a button; idx is its index in buttons()
	zoneSetting                     // a row of the settings; idx is its index in config.Settings
	zoneLink                        // a link; idx is its index in shownLinks()
	zoneCrumb                       // a part of the header's breadcrumbs; idx is a crumb* screen
)

type zone struct {
	kind zoneKind
	idx  int
}

// clickMsg is a left click on a zone. key identifies what was clicked when
// the screen was drawn: the button's key, the list item's key or the link.
type clickMsg struct {
	zone
	key string
}

const markPrefix = "\x1b[7777;"

// mark makes every line of s clickable as z.
func mark(z zone, s string) string {
	start := fmt.Sprintf("%s1;%d;%dz", markPrefix, z.kind, z.idx)
	end := fmt.Sprintf("%s0;%d;%dz", markPrefix, z.kind, z.idx)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = start + l + end
	}
	return strings.Join(lines, "\n")
}

// hitArea is where a zone ended up on one line of the screen: columns x0 up
// to (but not including) x1 of line y.
type hitArea struct {
	zone
	y, x0, x1 int
}

// findZones removes the markers from a rendered view and returns where the
// marked parts are. A zone that a long line was wrapped or cut in the middle
// of runs to the edge of the screen.
func findZones(view string) (string, []hitArea) {
	if !strings.Contains(view, markPrefix) {
		return view, nil
	}
	var areas []hitArea
	lines := strings.Split(view, "\n")
	for y, line := range lines {
		if !strings.Contains(line, markPrefix) {
			continue
		}
		var b strings.Builder
		open := map[zone]int{}
		col := 0
		for {
			i := strings.Index(line, markPrefix)
			if i < 0 {
				b.WriteString(line)
				break
			}
			b.WriteString(line[:i])
			col += ansi.StringWidth(line[:i])
			j := strings.IndexByte(line[i:], 'z')
			if j < 0 {
				b.WriteString(line[i:])
				break
			}
			params := strings.Split(line[i+len(markPrefix):i+j], ";")
			line = line[i+j+1:]
			if len(params) != 3 {
				continue
			}
			kind, _ := strconv.Atoi(params[1])
			idx, _ := strconv.Atoi(params[2])
			z := zone{kind: zoneKind(kind), idx: idx}
			if params[0] == "1" {
				open[z] = col
				continue
			}
			x0, ok := open[z]
			if !ok {
				x0 = 0 // started on the line above
			}
			delete(open, z)
			areas = append(areas, hitArea{zone: z, y: y, x0: x0, x1: col})
		}
		for z, x0 := range open {
			areas = append(areas, hitArea{zone: z, y: y, x0: x0, x1: 1 << 30})
		}
		lines[y] = b.String()
	}
	return strings.Join(lines, "\n"), areas
}

// zoneAt returns the zone at a point on the screen.
func zoneAt(areas []hitArea, x, y int) (zone, bool) {
	for _, a := range areas {
		if a.y == y && x >= a.x0 && x < a.x1 {
			return a.zone, true
		}
	}
	return zone{}, false
}

// onMouse turns left clicks on the zones in areas into clickMsgs. It's made
// with the model as it was drawn, so a click acts on what the user saw even
// if the screen has changed since.
func (m model) onMouse(areas []hitArea) func(tea.MouseMsg) tea.Cmd {
	buttons := m.buttons()
	items := m.items()
	links := m.shownLinks()
	return func(msg tea.MouseMsg) tea.Cmd {
		click, ok := msg.(tea.MouseClickMsg)
		if !ok || click.Button != tea.MouseLeft {
			return nil
		}
		z, ok := zoneAt(areas, click.X, click.Y)
		if !ok {
			return nil
		}
		c := clickMsg{zone: z}
		switch z.kind {
		case zoneButton:
			if z.idx >= len(buttons) {
				return nil
			}
			c.key = buttons[z.idx].key
		case zoneItem:
			if z.idx >= len(items) {
				return nil
			}
			c.key = items[z.idx].key()
		case zoneLink:
			if z.idx >= len(links) {
				return nil
			}
			c.key = links[z.idx]
		}
		return func() tea.Msg { return c }
	}
}
