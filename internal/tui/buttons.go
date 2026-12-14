package tui

import (
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// button is something the user can do right now, shown under the header's
// rule. Clicking it is the same as pressing its key.
type button struct {
	key   string // the key press it stands for, as tea.KeyPressMsg.String() reports it
	label string
}

// keyLabel is how a key is shown on a button.
func keyLabel(k string) string {
	switch k {
	case "enter":
		return "↵"
	case "alt+enter":
		return "alt+↵"
	case "shift+enter":
		return "shift+↵"
	}
	return k
}

// keyPress makes the key press a button stands for.
func keyPress(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "alt+enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}
	case "shift+enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	r, _ := utf8.DecodeRuneInString(k)
	return tea.KeyPressMsg{Code: r, Text: k}
}

func (s styles) renderButton(b button) string {
	return s.button.Render(" ") + s.buttonKey.Render(keyLabel(b.key)) + s.button.Render(" "+b.label+" ")
}

// groupBreak goes between groups of related buttons in a list of them. When
// the buttons take more than one row, the rows break between groups where
// they can.
var groupBreak = button{}

// cornerLeft reports whether a button goes in the top left-hand corner: esc
// (back) first, then enter (open, or do the main thing).
func cornerLeft(b button) bool {
	return b.key == "esc" || b.key == "enter"
}

// cornerRight reports whether a button goes in the top right-hand corner:
// settings, then quit.
func cornerRight(b button) bool {
	return b.key == "s" || b.key == "q" || b.key == "ctrl+c"
}

// buttonRows lays out buttons in rows of the given width. esc and enter go in
// the top left-hand corner and settings and quit in the top right-hand one.
// The rest follow the left-hand corner, on as many rows as they need. If
// there's a lead (a question the buttons answer), the buttons follow it
// instead, with the question wrapped if it's long.
func (m model) buttonRows(width int, lead string, buttons []button) []string {
	s := m.styles
	join := func(idx []int) string {
		parts := make([]string, len(idx))
		for j, i := range idx {
			parts[j] = mark(zone{zoneButton, i}, s.renderButton(buttons[i]))
		}
		return strings.Join(parts, " ")
	}
	var all []int
	for i, b := range buttons {
		if b != groupBreak {
			all = append(all, i)
		}
	}
	if lead != "" {
		return leadRows(width, lead, join(all), s.confirm)
	}

	var left, right, middle []int
	var breaks []bool // breaks[j]: a new group starts at middle[j]
	for _, want := range []string{"esc", "enter"} {
		for i, b := range buttons {
			if b.key == want {
				left = append(left, i)
			}
		}
	}
	newGroup := false
	for i, b := range buttons {
		switch {
		case b == groupBreak:
			newGroup = true
		case cornerRight(b):
			right = append(right, i)
		case !cornerLeft(b):
			middle = append(middle, i)
			breaks = append(breaks, newGroup && len(middle) > 1)
			newGroup = false
		}
	}

	// The corners share the first row. If they don't fit, the left-hand
	// buttons after the first go down a row.
	r := join(right)
	corners := [][]int{left}
	for k := len(left); k > 1; k-- {
		if lipgloss.Width(join(left[:k]))+2+lipgloss.Width(r) <= width {
			break
		}
		corners = [][]int{left[:k-1], left[k-1:]}
	}
	room := make([]int, len(corners))
	for i, c := range corners {
		room[i] = width
		if len(c) > 0 {
			room[i] -= lipgloss.Width(join(c)) + 2
		}
	}
	if r != "" {
		room[0] -= lipgloss.Width(r) + 2
	}
	widths := make([]int, len(middle))
	for j, i := range middle {
		widths[j] = lipgloss.Width(s.renderButton(buttons[i]))
	}
	// The middle buttons share the top row with the corners only if they
	// all fit there. Otherwise they all go under it.
	if all := lipgloss.Width(join(middle)); all > room[0] {
		room[0] = 0
	}
	split := splitRows(widths, breaks, width, room)

	rows := make([]string, len(split))
	for i, part := range split {
		mid := middle[part[0]:part[1]]
		var l, rr string
		if i < len(corners) {
			l = join(corners[i])
		}
		if i == 0 {
			rr = r
		}
		rows[i] = layoutRow(width, l, join(mid), rr)
	}
	return rows
}

// splitRows splits the middle buttons, with these widths, into rows: as
// few as fit, at least as many as the corners take (with room for the
// middle buttons on each of those rows, and the full width on the rest). Of
// the ways to do that, it picks the one that splits the fewest groups, then
// puts buttons on the fewest rows (so if they don't fit next to the
// corners, they go together on the row under them), then keeps the rows
// about the same width. Each row is a range of the buttons: [start, end).
func splitRows(widths []int, breaks []bool, width int, room []int) [][2]int {
	n := len(widths)
	partWidth := func(start, end int) int {
		w := max(0, end-start-1) // the spaces between buttons
		for _, bw := range widths[start:end] {
			w += bw
		}
		return w
	}
	roomFor := func(row int) int {
		if row < len(room) {
			return room[row]
		}
		return width
	}
	for rows := len(room); rows <= n+len(room); rows++ {
		var best [][2]int
		bestSplits, bestUsed, bestWidest := 0, 0, 0
		// ends[i] is where row i ends. Rows past the corners' can't be empty.
		var try func(row, from int, ends []int)
		try = func(row, from int, ends []int) {
			if row == rows-1 {
				ends = append(ends, n)
				var split [][2]int
				splits, used, widest, start := 0, 0, 0, 0
				for i, end := range ends {
					if end == start && i >= len(room) {
						return
					}
					w := partWidth(start, end)
					if w > roomFor(i) {
						return
					}
					if start > 0 && start < end && !breaks[start] {
						splits++
					}
					if end > start {
						used++
					}
					widest = max(widest, w)
					split = append(split, [2]int{start, end})
					start = end
				}
				better := splits < bestSplits ||
					splits == bestSplits && (used < bestUsed || used == bestUsed && widest < bestWidest)
				if best == nil || better {
					best, bestSplits, bestUsed, bestWidest = split, splits, used, widest
				}
				return
			}
			for end := from; end <= n; end++ {
				try(row+1, end, append(ends[:len(ends):len(ends)], end))
			}
		}
		try(0, 0, nil)
		if best != nil {
			return best
		}
	}
	// Too narrow for even one button a row: one each, cut short.
	split := make([][2]int, len(room))
	for i := range n {
		split = append(split, [2]int{i, i + 1})
	}
	return split
}

// layoutRow lays out a row with l at the left-hand end, mid after it and r
// at the right-hand end.
func layoutRow(width int, l, mid, r string) string {
	lw, mw, rw := lipgloss.Width(l), lipgloss.Width(mid), lipgloss.Width(r)
	if lw+mw+rw > width {
		return truncate(strings.TrimSpace(strings.Join([]string{l, mid, r}, " ")), width)
	}
	start := 0
	if l != "" && mid != "" {
		start = min(lw+2, width-rw-mw)
	} else if l != "" {
		start = lw
	}
	return l + strings.Repeat(" ", start-lw) + mid + strings.Repeat(" ", max(0, width-start-mw-rw)) + r
}

// leadRows lays out a question with the buttons that answer it after it,
// wrapping the question if the row is too narrow.
func leadRows(width int, lead, bar string, style lipgloss.Style) []string {
	bw := lipgloss.Width(bar)
	if lipgloss.Width(lead)+2+bw <= width {
		return []string{style.Render(lead) + "  " + bar}
	}
	lines := strings.Split(ansi.Wordwrap(lead, width, ""), "\n")
	for i, l := range lines {
		lines[i] = style.Render(truncate(strings.TrimRight(l, " "), width))
	}
	last := len(lines) - 1
	if lipgloss.Width(lines[last])+2+bw <= width {
		lines[last] += "  " + bar
	} else {
		lines = append(lines, bar)
	}
	return lines
}
