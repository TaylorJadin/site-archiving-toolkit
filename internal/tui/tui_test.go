package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/TaylorJadin/site-archiving-toolkit/internal/config"
	"github.com/TaylorJadin/site-archiving-toolkit/internal/toolkit"
)

func testModel(t *testing.T) model {
	t.Helper()
	cfg, _, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(context.Background(), cfg, "test")
	m.dockerChecked = true
	return m
}

func busyStatus() toolkit.Status {
	return toolkit.Status{
		RunnerRunning: true,
		Server:        toolkit.ServerState{Running: true},
		Current: &toolkit.Current{
			URL: "https://example.com/" + strings.Repeat("long/", 30), ID: "2026-01-01T000000-example.com",
			Dir: "/crawls/INCOMPLETE-2026-01-01T000000-example.com", Started: time.Now().Add(-time.Hour),
			State: "crawling", Stats: &toolkit.BrowsertrixStats{Crawled: 5, Total: 20, Failed: 1},
		},
		Queue: []toolkit.Job{
			{File: "/q/1.job", URL: "https://a.com"}, {File: "/q/2.job", URL: "https://b.com"},
			{File: "/q/3.job", URL: "https://c.com"}, {File: "/q/4.job", URL: "https://d.com"},
		},
		History: []toolkit.HistoryEntry{{Time: time.Now(), Result: "complete", URL: "https://x.com"}},
	}
}

func testCrawls() []toolkit.Crawl {
	return []toolkit.Crawl{
		{Folder: "INCOMPLETE-2026-01-01T000000-example.com", Site: "example.com", Incomplete: true, Time: time.Now()},
		{Folder: "INCOMPLETE-2025-02-01T000000-failed.org", Site: "failed.org", Incomplete: true, Result: "failed"},
		{Folder: "2025-01-01T000000-example.org", Site: "example.org", HasArchive: true, Result: "finished with errors"},
		{Folder: "2024-01-01T000000-" + strings.Repeat("long", 40) + ".org", Site: strings.Repeat("long", 40) + ".org", HasArchive: true},
	}
}

// Render every screen in every state at a range of sizes to catch layout
// panics and lines that don't fit.
func TestViewsRenderAtManySizes(t *testing.T) {
	base := testModel(t)

	busy := base
	busy.status = busyStatus()
	busy.status.Server.Dir = base.cfg.Dir
	busy.crawls = testCrawls()
	for i := 0; i < 30; i++ {
		busy.crawls = append(busy.crawls, toolkit.Crawl{Folder: "f" + string(rune('a'+i)), Site: "site.com", HasArchive: true})
	}
	busy.sizes = map[string]int64{"2025-01-01T000000-example.org": 123456789}
	busy.parsed = toolkit.ParseURLs("example.com nope https://x.org")
	busy.logLines = []logLine{{text: "hello", level: toolkit.LevelError}, {text: strings.Repeat("x", 400)}}
	busy.logFor = logTarget{id: "2026-01-01T000000-example.com", title: "https://example.com/"}
	busy.logFound = true

	building := base
	building.building = true
	building.buildLines = []string{"#1 building", strings.Repeat("x", 300)}
	building.logFor = logTarget{build: true, title: "Crawler setup"}

	failed := base
	failed.buildErr = errors.New("build failed\nsecond line")

	noDocker := base
	noDocker.dockerErr = errors.New("Docker isn't running")

	confirming := busy
	confirming.confirm = &confirmation{prompt: "Really?", yes: func(*model) tea.Cmd { return nil }}

	// Serving one finished crawl, which has long links, or all of them.
	serving := busy
	long := testCrawls()[3]
	serving.logFor = logTarget{id: long.ID(), title: "https://" + long.Site}
	serving.status.Server = toolkit.ServerState{Running: true, Dir: base.cfg.Dir, Folder: long.Folder}
	servingAll := serving
	servingAll.status.Server.All = true
	longConfirm := serving
	longConfirm.confirm = &confirmation{prompt: "Delete " + long.Site + "? This can't be undone.", yes: func(*model) tea.Cmd { return nil }}

	states := map[string]model{
		"idle": base, "busy": busy, "building": building, "failed": failed, "noDocker": noDocker,
		"confirm": confirming, "serving": serving, "servingAll": servingAll, "longConfirm": longConfirm,
	}
	sizes := [][2]int{{0, 0}, {10, 5}, {49, 14}, {50, 15}, {70, 22}, {120, 40}, {300, 100}}
	screens := []screen{screenHome, screenLog, screenSettings}

	for name, st := range states {
		for _, size := range sizes {
			for _, sc := range screens {
				for _, inBox := range []bool{false, true} {
					m := st
					m.screen = sc
					if inBox {
						m.focusInput()
						m.input.SetValue(strings.Repeat("https://example.com/long/path\n", 8))
						m.parsed = toolkit.ParseURLs(m.input.Value())
					} else {
						m.blurInput()
					}
					updated, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					m = updated.(model)
					m.syncCursor()
					m.moveCursor(3) // scroll partway down the list
					m.editing = sc == screenSettings && name == "busy"
					v := m.View()
					if strings.Contains(v.Content, markPrefix) {
						t.Errorf("%s/screen %d at %dx%d: click markers were left in the view", name, sc, size[0], size[1])
					}
					if size[0] >= 50 && size[1] >= 15 {
						for i, line := range strings.Split(v.Content, "\n") {
							if w := lipgloss.Width(line); w > size[0] {
								t.Errorf("%s/screen %d/box %v at %dx%d: line %d is %d wide", name, sc, inBox, size[0], size[1], i, w)
							}
						}
						if h := len(strings.Split(v.Content, "\n")); h > size[1] {
							t.Errorf("%s/screen %d/box %v at %dx%d: %d lines tall", name, sc, inBox, size[0], size[1], h)
						}
					}
				}
			}
		}
	}
}

func press(t *testing.T, m model, keys ...string) model {
	t.Helper()
	for _, k := range keys {
		var key tea.Key
		switch k {
		case "esc":
			key = tea.Key{Code: tea.KeyEscape}
		case "enter":
			key = tea.Key{Code: tea.KeyEnter}
		case "down":
			key = tea.Key{Code: tea.KeyDown}
		case "up":
			key = tea.Key{Code: tea.KeyUp}
		case "left":
			key = tea.Key{Code: tea.KeyLeft}
		case "right":
			key = tea.Key{Code: tea.KeyRight}
		case "backspace":
			key = tea.Key{Code: tea.KeyBackspace}
		case "delete":
			key = tea.Key{Code: tea.KeyDelete}
		default:
			key = tea.Key{Code: rune(k[0]), Text: k}
		}
		next, _ := m.handleKey(tea.KeyPressMsg(key))
		m = next.(model)
	}
	return m
}

func TestScreens(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(model)

	// The app opens with the add box focused, where every key is typing.
	if m.screen != screenHome || !m.inputFocused {
		t.Fatalf("opened on screen %d, box focused %v", m.screen, m.inputFocused)
	}
	m = press(t, m, "a", "q", "s")
	if !m.inputFocused || m.input.Value() != "aqs" {
		t.Fatalf("typing: box focused %v, input %q", m.inputFocused, m.input.Value())
	}
	m = press(t, m, "esc")
	if m.inputFocused || m.screen != screenHome {
		t.Fatalf("esc: box focused %v, screen %d", m.inputFocused, m.screen)
	}
	m = press(t, m, "a")
	if !m.inputFocused || m.input.Value() != "aqs" {
		t.Errorf("a: box focused %v, input %q (text should be kept)", m.inputFocused, m.input.Value())
	}
	m = press(t, m, "esc", "s")
	if m.screen != screenSettings {
		t.Errorf("s: screen %d", m.screen)
	}
	m = press(t, m, "esc")
	if m.screen != screenHome || m.inputFocused {
		t.Errorf("esc from settings: screen %d, box focused %v", m.screen, m.inputFocused)
	}

	// Enter with nothing typed just moves down to the list.
	m.input.Reset()
	m = press(t, m, "a", "enter")
	if m.inputFocused || m.confirm != nil || m.flashErr {
		t.Errorf("enter with an empty box: focused %v, flash %q", m.inputFocused, m.flash)
	}
	// A bad URL keeps the box open and says what's wrong.
	m = press(t, m, "a", "n", "o", "p", "e", "enter")
	if !m.inputFocused || !m.flashErr {
		t.Errorf("enter with a bad URL: focused %v, flash %q", m.inputFocused, m.flash)
	}
}

func TestHomeListNavigation(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(model)
	m.status = busyStatus()
	m.crawls = testCrawls()
	m.syncCursor()

	// The crawl in progress, 4 waiting sites, the web server, and 3 finished
	// crawls (the crawl in progress isn't listed again with them).
	items := m.items()
	if len(items) != 9 || items[0].kind != itemCurrent || items[1].kind != itemQueued || items[5].kind != itemServer || items[6].kind != itemCrawl {
		t.Fatalf("items = %+v", items)
	}

	// Nothing is selected while the box has the keyboard. ↓ moves out of it
	// to the top of the list, and ↑ from there goes back.
	if _, ok := m.selectedItem(); ok {
		t.Errorf("an item is selected while typing")
	}
	m = press(t, m, "down")
	if m.inputFocused || m.cursor != 0 {
		t.Fatalf("down from the box: focused %v, cursor %d", m.inputFocused, m.cursor)
	}
	m = press(t, m, "up")
	if !m.inputFocused {
		t.Fatalf("up from the top of the list should go back to the box")
	}
	// ↓ stays in the box until the cursor is on its last line.
	m = press(t, m, "x")
	m.input.InsertString("\ny")
	m.input.CursorUp()
	m = press(t, m, "down")
	if !m.inputFocused {
		t.Errorf("down from the first of two lines left the box")
	}
	m = press(t, m, "down")
	if m.inputFocused {
		t.Errorf("down from the last line didn't leave the box")
	}

	// enter on the crawl in progress shows its log.
	m = press(t, m, "enter")
	if m.screen != screenLog || m.logFor.id != "2026-01-01T000000-example.com" {
		t.Errorf("enter: screen %d, log %+v", m.screen, m.logFor)
	}
	m = press(t, m, "esc", "down", "down")
	if it, _ := m.selectedItem(); it.kind != itemQueued || it.job.URL != "https://b.com" {
		t.Fatalf("down twice selected %+v", it)
	}

	// When a.com starts crawling, the selection stays on b.com.
	st := busyStatus()
	st.Current.ID, st.Current.URL = "2026-01-01T010000-a.com", "https://a.com"
	st.Queue = st.Queue[1:]
	updated, _ = m.handleStatus(statusMsg{status: st})
	m = updated.(model)
	if it, _ := m.selectedItem(); it.job.URL != "https://b.com" || m.cursor != 1 {
		t.Errorf("after a.com started: cursor %d, selected %+v", m.cursor, it)
	}

	// The end key goes to the last finished crawl, and down stops there.
	m = press(t, m, "G", "down")
	if it, _ := m.selectedItem(); it.kind != itemCrawl || it.crawl.Site != testCrawls()[3].Site {
		t.Errorf("end selected %+v", it)
	}
	m = press(t, m, "enter")
	if m.screen != screenLog || m.logFor.id != testCrawls()[3].Folder {
		t.Errorf("enter on a crawl: screen %d, log %+v", m.screen, m.logFor)
	}
	// Its screen offers to serve it or delete it.
	if got := buttonKeys(m.buttons()); got != "esc enter d s q" {
		t.Errorf("buttons for a finished crawl: %s", got)
	}
	for _, k := range []string{"d", "delete", "backspace"} {
		m = press(t, m, k)
		if m.confirm == nil || !strings.Contains(m.confirm.prompt, "Delete") {
			t.Errorf("%s on a crawl's screen should ask to delete it: %+v", k, m.confirm)
		}
		m = press(t, m, "n")
	}
	// ← goes back, and → opens the selected crawl again, as in ncdu.
	m = press(t, m, "left")
	if m.screen != screenHome {
		t.Errorf("left on a crawl's screen: screen %d", m.screen)
	}
	m = press(t, m, "right")
	if m.screen != screenLog || m.logFor.id != testCrawls()[3].Folder {
		t.Errorf("right on a crawl: screen %d, log %+v", m.screen, m.logFor)
	}
	m = press(t, m, "h", "l", "h")
	if m.screen != screenHome {
		t.Errorf("h and l: screen %d", m.screen)
	}
	for _, k := range []string{"d", "delete", "backspace"} {
		m = press(t, m, k)
		if m.screen != screenHome || m.confirm == nil || !strings.Contains(m.confirm.prompt, "Delete") {
			t.Errorf("%s on a crawl should ask to delete it: screen %d, %+v", k, m.screen, m.confirm)
		}
		m = press(t, m, "n")
	}
}

func buttonKeys(buttons []button) string {
	var keys []string
	for _, b := range buttons {
		if b != groupBreak {
			keys = append(keys, b.key)
		}
	}
	return strings.Join(keys, " ")
}

func TestButtonRows(t *testing.T) {
	m := testModel(t)
	strip := func(rows []string) []string {
		for i := range rows {
			rows[i] = ansi.Strip(rows[i])
		}
		return rows
	}

	// esc and enter go in the top left-hand corner, in that order, and
	// settings and quit in the top right; the rest follow esc and enter.
	home := []button{{"enter", "Open"}, {"d", "Delete"}, groupBreak, {"esc", "Back"}, {"a", "Add sites"}, {"s", "Settings"}, {"q", "Quit"}}
	rows := strip(m.buttonRows(80, "", home))
	if len(rows) != 1 || lipgloss.Width(rows[0]) != 80 || !strings.HasPrefix(rows[0], " esc Back   ↵ Open    d Delete   a Add sites ") ||
		!strings.HasSuffix(rows[0], " a Add sites                s Settings   q Quit ") {
		t.Errorf("got %q", rows)
	}

	// Too wide for one row: the middle ones go on the row under the
	// corners, together if they fit there, or else split between groups.
	crawl := []button{{"esc", "Back"}, {"p", "Print archive"}, {"c", "Copy link"}, {"z", "Copy zip link"}, groupBreak, {"d", "Delete"}, {"s", "Settings"}, {"q", "Quit"}}
	if rows := strip(m.buttonRows(100, "", crawl)); len(rows) != 1 || !strings.Contains(rows[0], "Print archive") {
		t.Errorf("wide enough: %q", rows)
	}
	rows = strip(m.buttonRows(76, "", crawl))
	if len(rows) != 2 || !strings.HasPrefix(rows[0], " esc Back   ") || !strings.HasSuffix(rows[0], "   s Settings   q Quit ") ||
		strings.Contains(rows[0], "Print") ||
		!strings.HasPrefix(rows[1], " p Print archive   c Copy link   z Copy zip link   d Delete ") || lipgloss.Width(rows[1]) != 76 {
		t.Errorf("two rows: %q", rows)
	}
	rows = strip(m.buttonRows(50, "", crawl))
	if len(rows) != 3 || !strings.HasPrefix(rows[1], " p Print archive   c Copy link   z Copy zip link ") ||
		!strings.HasPrefix(rows[2], " d Delete ") || strings.TrimSpace(rows[2]) != "d Delete" {
		t.Errorf("three rows: %q", rows)
	}

	// While typing at the narrowest, enter goes down a row so quit stays in
	// the top right-hand corner.
	rows = strip(m.buttonRows(46, "", m.boxButtons()))
	if len(rows) != 2 || !strings.HasPrefix(rows[0], " esc Go to list ") || !strings.HasSuffix(rows[0], " ctrl+c Quit ") ||
		strings.TrimSpace(rows[1]) != "↵ Add to queue" {
		t.Errorf("typing, narrow: %q", rows)
	}
	for _, w := range []int{46, 60, 80} {
		all := strings.Join(strip(m.buttonRows(w, "", crawl)), "\n")
		for _, b := range crawl {
			if b != groupBreak && strings.Count(all, b.label) != 1 {
				t.Errorf("width %d: %q appears %d times in %q", w, b.label, strings.Count(all, b.label), all)
			}
		}
		for _, r := range strings.Split(all, "\n") {
			if lipgloss.Width(r) != w {
				t.Errorf("width %d: row %q is %d wide", w, r, lipgloss.Width(r))
			}
		}
	}

	// A question goes before its buttons, and wraps if it's long.
	yesNo := []button{{"y", "Yes"}, {"n", "No"}}
	if rows = strip(m.buttonRows(60, "Delete it?", yesNo)); len(rows) != 1 || rows[0] != "Delete it?   y Yes   n No " {
		t.Errorf("question: got %q", rows)
	}
	rows = strip(m.buttonRows(46, "Delete example.org (Today 1:10 PM)? This can't be undone.", yesNo))
	if len(rows) != 2 || rows[0] != "Delete example.org (Today 1:10 PM)? This can't" || rows[1] != "be undone.   y Yes   n No " {
		t.Errorf("long question: got %q", rows)
	}
}

func TestKeys(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(model)
	m.status = busyStatus()
	m.crawls = testCrawls()
	m.syncCursor()
	m = press(t, m, "esc")

	// esc goes back and forth between the list and the box.
	if m.inputFocused || m.buttons()[0] != (button{"esc", "Add sites"}) {
		t.Fatalf("on the list: focused %v, buttons %+v", m.inputFocused, m.buttons())
	}
	if m = press(t, m, "esc"); !m.inputFocused || m.confirm != nil {
		t.Fatalf("esc on the list: focused %v, confirm %+v", m.inputFocused, m.confirm)
	}
	if m = press(t, m, "esc"); m.inputFocused {
		t.Fatalf("esc in the box didn't go to the list")
	}

	// x clears the queue; shift with d, delete or backspace doesn't.
	if next, _ := m.handleKey(keyPress("x")); next.(model).confirm == nil || !strings.Contains(next.(model).confirm.prompt, "from the queue") {
		t.Errorf("x: %+v", next.(model).confirm)
	}
	for _, k := range []tea.Key{{Code: 'd', Text: "D", Mod: tea.ModShift}, {Code: tea.KeyDelete, Mod: tea.ModShift}, {Code: tea.KeyBackspace, Mod: tea.ModShift}} {
		if next, _ := m.handleKey(tea.KeyPressMsg(k)); next.(model).confirm != nil {
			t.Errorf("%s asked %q", tea.KeyPressMsg(k).String(), next.(model).confirm.prompt)
		}
	}

	// q quits from a crawl's screen, and settings opened there go back to it.
	m = press(t, m, "G", "enter")
	if _, cmd := m.handleKey(keyPress("q")); cmd == nil || cmd() != tea.Quit() {
		t.Errorf("q on a crawl's screen doesn't quit")
	}
	id := m.logFor.id
	m = press(t, m, "s")
	if m.screen != screenSettings {
		t.Fatalf("s on a crawl's screen: screen %d", m.screen)
	}
	m = press(t, m, "esc")
	if m.screen != screenLog || m.logFor.id != id {
		t.Errorf("esc from settings: screen %d, log %+v", m.screen, m.logFor)
	}

	// While typing, quit is ctrl+c (q types a q).
	m = press(t, m, "esc", "a")
	if got := buttonKeys(m.buttons()); !strings.HasPrefix(got, "esc enter ") || !strings.HasSuffix(got, " ctrl+c") {
		t.Errorf("buttons while typing: %s", got)
	}
	if _, cmd := m.handleKey(keyPress("ctrl+c")); cmd == nil || cmd() != tea.Quit() {
		t.Errorf("ctrl+c doesn't quit")
	}
}

func TestKeyPressMatchesButtons(t *testing.T) {
	for _, k := range []string{"enter", "alt+enter", "esc", "d", "s", "G", "x", "ctrl+c"} {
		if got := keyPress(k).String(); got != k {
			t.Errorf("keyPress(%q).String() = %q", k, got)
		}
	}
}

func TestFindZones(t *testing.T) {
	view := "  " + mark(zone{zoneButton, 2}, "\x1b[1mOK\x1b[m") + " " + mark(zone{zoneItem, 1}, "a\nbc")
	content, areas := findZones(view)
	if content != "  \x1b[1mOK\x1b[m a\nbc" {
		t.Errorf("content = %q", content)
	}
	want := []hitArea{
		{zone: zone{zoneButton, 2}, y: 0, x0: 2, x1: 4},
		{zone: zone{zoneItem, 1}, y: 0, x0: 5, x1: 6},
		{zone: zone{zoneItem, 1}, y: 1, x0: 0, x1: 2},
	}
	if len(areas) != len(want) {
		t.Fatalf("areas = %+v", areas)
	}
	for i := range want {
		if areas[i] != want[i] {
			t.Errorf("area %d = %+v, want %+v", i, areas[i], want[i])
		}
	}
	if z, ok := zoneAt(areas, 3, 0); !ok || z != (zone{zoneButton, 2}) {
		t.Errorf("zoneAt(3, 0) = %+v, %v", z, ok)
	}
	if _, ok := zoneAt(areas, 4, 0); ok {
		t.Errorf("zoneAt(4, 0) should be empty")
	}
}

// click finds where something was drawn on screen and clicks it there.
func click(t *testing.T, m model, find func(zone) bool) model {
	t.Helper()
	_, areas := findZones(m.render())
	for _, a := range areas {
		if find(a.zone) {
			cmd := m.onMouse(areas)(tea.MouseClickMsg{X: a.x0, Y: a.y, Button: tea.MouseLeft})
			if cmd == nil {
				t.Fatalf("clicking %+v did nothing", a.zone)
			}
			next, _ := m.Update(cmd())
			return next.(model)
		}
	}
	t.Fatalf("nothing to click on screen")
	return m
}

func TestMouse(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(model)
	m.status = busyStatus()
	m.crawls = testCrawls()
	m.syncCursor()

	// Clicking an item selects it, and clicking it again opens it.
	m = click(t, m, func(z zone) bool { return z == zone{zoneItem, 6} })
	if m.inputFocused || m.cursor != 6 || m.screen != screenHome {
		t.Fatalf("first click: focused %v, cursor %d, screen %d", m.inputFocused, m.cursor, m.screen)
	}
	m = click(t, m, func(z zone) bool { return z == zone{zoneItem, 6} })
	if m.screen != screenLog || m.logFor.id != testCrawls()[1].ID() {
		t.Fatalf("second click: screen %d, log %+v", m.screen, m.logFor)
	}

	// Buttons do what their key does: esc goes back.
	m = click(t, m, func(z zone) bool { return z.kind == zoneButton && m.buttons()[z.idx].key == "esc" })
	if m.screen != screenHome {
		t.Fatalf("back button: screen %d", m.screen)
	}
	// Clicking the box gives it the keyboard.
	m = click(t, m, func(z zone) bool { return z.kind == zoneInput })
	if !m.inputFocused {
		t.Errorf("clicking the box didn't focus it")
	}
	// The wheel moves down out of the box and through the list.
	for range 2 {
		updated, _ = m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
		m = updated.(model)
	}
	if m.inputFocused || m.cursor != 1 {
		t.Errorf("wheel: focused %v, cursor %d", m.inputFocused, m.cursor)
	}
	// Settings can be clicked: once to select, again to change.
	m = press(t, m, "s")
	m = click(t, m, func(z zone) bool { return z == zone{zoneSetting, 1} })
	if m.settingCursor != 1 || m.cfg.Bool(config.RedirectTemplate) {
		t.Fatalf("first click on a setting: cursor %d", m.settingCursor)
	}
	m = click(t, m, func(z zone) bool { return z == zone{zoneSetting, 1} })
	if !m.cfg.Bool(config.RedirectTemplate) {
		t.Errorf("second click didn't turn %s on", config.RedirectTemplate)
	}
}

// clickedLink is the link a click on the i-th link on screen opens.
func clickedLink(t *testing.T, m model, i int) string {
	t.Helper()
	_, areas := findZones(m.render())
	for _, a := range areas {
		if a.zone == (zone{zoneLink, i}) {
			cmd := m.onMouse(areas)(tea.MouseClickMsg{X: a.x0, Y: a.y, Button: tea.MouseLeft})
			if cmd == nil {
				t.Fatalf("clicking link %d did nothing", i)
			}
			return cmd().(clickMsg).key
		}
	}
	t.Fatalf("link %d isn't on screen", i)
	return ""
}

func TestServing(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(model)
	m.crawls = testCrawls()
	m.syncCursor()
	c, other, failed := m.crawls[2], m.crawls[3], m.crawls[1]
	updated, _ = m.openLog(logTarget{id: c.ID(), title: c.Site})
	m = updated.(model)
	base := "http://localhost/"
	all := toolkit.ServerState{Running: true, Dir: m.cfg.Dir, All: true}
	one := func(c toolkit.Crawl) toolkit.ServerState {
		return toolkit.ServerState{Running: true, Dir: m.cfg.Dir, Folder: c.Folder}
	}
	serve := func(st toolkit.ServerState) {
		updated, _ := m.Update(doneMsg{server: &st})
		m = updated.(model)
	}
	screen := func() string { return ansi.Strip(m.View().Content) }
	// inOrder checks that each of want is on screen after the one before.
	inOrder := func(want ...string) {
		t.Helper()
		view, at := screen(), 0
		for _, w := range want {
			i := strings.Index(view[at:], w)
			if i < 0 {
				t.Errorf("%q isn't on screen after %q:\n%s", w, view[:at], view)
				return
			}
			at += i + len(w)
		}
	}
	// enter presses enter and checks the button for it.
	buttons := func(keys, enter string) {
		t.Helper()
		got := buttonKeys(m.buttons())
		if got != keys || (enter != "" && m.buttons()[1].label != enter) {
			t.Errorf("buttons %+v, want %s with enter %q", m.buttons(), keys, enter)
		}
	}
	// ask presses enter and checks the question it asks.
	ask := func(want string) {
		t.Helper()
		m = press(t, m, "enter")
		if m.confirm == nil || m.confirm.prompt != want {
			t.Fatalf("enter asked %+v, want %q", m.confirm, want)
		}
	}
	// yes says yes and checks what the app gets busy with.
	yes := func(want string) {
		t.Helper()
		next, cmd := m.handleKey(keyPress("y"))
		if m = next.(model); cmd == nil || m.busy != want {
			t.Fatalf("yes: busy %q, want %q", m.busy, want)
		}
	}
	// copies presses a key and checks what it says it copied, if anything.
	copies := func(key, want string) {
		t.Helper()
		m.flash = ""
		if m = press(t, m, key); m.flash != want {
			t.Errorf("%s: flash %q, want %q", key, m.flash, want)
		}
	}

	// With the server off, the crawl's screen says how to serve it, and
	// enter asks first. The header doesn't show the server.
	buttons("esc enter d s q", "Serve archive")
	if !strings.Contains(screen(), "Press enter to serve this archive") || strings.Contains(screen(), "Server") {
		t.Errorf("server off:\n%s", screen())
	}
	ask("Start the server to view example.org in a browser?")
	yes("Serving example.org")

	// Serving it shows its links straight away, which can be clicked or
	// copied (with keys that have no buttons), and enter offers to stop it.
	serve(one(c))
	buttons("esc enter d s q", "Stop server")
	inOrder("Link       "+base+c.Folder+"/", "Zip file   "+base+c.Folder+".zip")
	if got := clickedLink(t, m, 1); got != base+c.Folder+".zip" {
		t.Errorf("clicking the zip link opens %q", got)
	}
	copies("c", "Copied the link to the archive")
	copies("z", "Copied the link to the zip file")
	ask("Stop serving example.org?")
	m = press(t, m, "n")

	// Another crawl's screen offers to serve that one instead.
	m = press(t, m, "esc")
	updated, _ = m.openLog(logTarget{id: other.ID(), title: other.Site})
	m = updated.(model)
	buttons("esc enter d s q", "Serve archive")
	if !strings.Contains(screen(), "The server is serving example.org") {
		t.Errorf("another crawl's screen:\n%s", screen())
	}
	copies("c", "")
	ask("Serve " + other.Site + " instead of example.org?")
	m = press(t, m, "n")

	// The list shows the server's status and what it serves, with its
	// links, just above the finished crawls (with their size in their
	// heading). enter on the status offers to stop it.
	m = press(t, m, "esc")
	m.sizes = map[string]int64{c.Folder: 1_234_567}
	m.blurInput()
	if it, _ := m.selectedItem(); it.kind != itemServer {
		t.Fatalf("selected %+v, want the server's status", it)
	}
	inOrder("\n  Server status: up", "  Serving example.org", "Link       "+base+c.Folder+"/", "Zip file   "+base+c.Folder+".zip",
		"Finished crawls  4 · 1.2 MB", "example.org", "● serving")
	buttons("esc enter s q", "Stop server")
	if got := clickedLink(t, m, 0); got != base+c.Folder+"/" {
		t.Errorf("clicking the link opens %q", got)
	}
	if got := clickedLink(t, m, 1); got != base+c.Folder+".zip" {
		t.Errorf("clicking the zip link opens %q", got)
	}
	copies("c", "Copied the server link")
	// → and l open crawls, so they don't do anything here; a click on the
	// selected status does what enter does.
	if m = press(t, m, "right", "l"); m.confirm != nil || m.screen != screenHome {
		t.Errorf("→ on the server: screen %d, asked %+v", m.screen, m.confirm)
	}
	m = click(t, m, func(z zone) bool { return z == zone{zoneItem, 0} })
	if m.confirm == nil {
		t.Errorf("clicking the selected server status didn't ask anything")
	}
	m = press(t, m, "n")
	ask("Stop serving example.org?")
	m = press(t, m, "n")

	// enter on what it serves offers to serve them all instead.
	m = press(t, m, "down")
	if it, _ := m.selectedItem(); it.kind != itemServing {
		t.Fatalf("selected %+v, want what the server serves", it)
	}
	buttons("esc enter s q", "Serve all")
	copies("z", "Copied the link to the zip file")
	ask("Serve all archives instead of just example.org?")
	m = press(t, m, "n")

	// c and z on a crawl copy its links if the server serves it, and do
	// nothing if it doesn't.
	m = press(t, m, "down", "down", "down")
	if it, _ := m.selectedItem(); it.crawl.Folder != c.Folder {
		t.Fatalf("selected %+v, want %s", it, c.Site)
	}
	buttons("esc enter d s q", "Open")
	copies("c", "Copied the link to the archive")
	copies("z", "Copied the link to the zip file")
	m = press(t, m, "down")
	copies("c", "")
	copies("z", "")

	// Serving everything: what it serves is the list of archives, with no
	// zip file, and enter there offers to stop the server. Every archive's
	// links can be copied.
	serve(all)
	copies("c", "Copied the link to the archive")
	m = press(t, m, "up", "up")
	copies("c", "")
	m = press(t, m, "g")
	inOrder("\n  Server status: up", "  Serving all archives", "Link       "+base, "Finished crawls")
	if strings.Contains(screen(), "Zip file") || strings.Contains(screen(), "● serving") {
		t.Errorf("home while serving all archives:\n%s", screen())
	}
	buttons("esc enter s q", "Stop server")
	m = press(t, m, "down")
	buttons("esc enter s q", "Stop server")
	copies("z", "")
	ask("Stop serving all archives?")
	m = press(t, m, "n")

	// A crawl's screen offers to serve just that one instead.
	updated, _ = m.openLog(logTarget{id: other.ID(), title: other.Site})
	m = updated.(model)
	buttons("esc enter d s q", "Serve only this")
	copies("c", "Copied the link to the archive")
	ask("Serve only " + other.Site + " instead of all archives?")
	yes("Serving " + other.Site)

	// A crawl with no archive can't be served.
	serve(toolkit.ServerState{})
	updated, _ = m.openLog(logTarget{id: failed.ID(), title: "failed"})
	m = updated.(model)
	buttons("esc d s q", "")
	if m = press(t, m, "enter"); m.confirm != nil {
		t.Errorf("enter on a failed crawl asked %q", m.confirm.prompt)
	}

	// With the server down, enter on its status offers to serve every
	// archive.
	m.goHome()
	m.blurInput()
	inOrder("\n  Server status: down", "Finished crawls")
	for _, it := range m.items() {
		if it.kind == itemServing {
			t.Errorf("the list says what the server serves while it's down")
		}
	}
	buttons("esc enter s q", "Start server")
	copies("c", "")
	ask("Start the server to view all archives in a browser?")
	yes("Starting the server")

	// The server is in the list even before there's anything to serve, as
	// it may be up already, waiting for the first crawl.
	m.crawls = nil
	m.status.Server = toolkit.ServerState{}
	m.syncCursor()
	if items := m.items(); len(items) != 1 || items[0].kind != itemServer {
		t.Errorf("the server isn't in the list with nothing to serve: %+v", items)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "\n  Server status: down") {
		t.Errorf("no server status with nothing to serve:\n%s", view)
	}
	m.busy = ""
	buttons("esc enter s q", "Start server")
	ask("Start the server to view all archives in a browser?")
	yes("Starting the server")
	m.status.Server = all
	if items := m.items(); len(items) != 2 || items[0].kind != itemServer || items[1].kind != itemServing {
		t.Errorf("the server isn't in the list to stop it with: %+v", items)
	}
}

func TestSelectionAfterLeavingTheBox(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(model)
	m.crawls = testCrawls()[2:]
	m.syncCursor()
	m = press(t, m, "esc")

	// Sites added from the box show up above the finished crawls; the
	// selection stays at the top rather than following the old first crawl.
	st := busyStatus()
	updated, _ = m.handleStatus(statusMsg{status: st})
	m = updated.(model)
	if it, _ := m.selectedItem(); it.kind != itemCurrent {
		t.Errorf("selected %+v, want the crawl in progress", it)
	}
	// Once the selection is moved, it follows its item again.
	m = press(t, m, "down", "down")
	st.Queue = st.Queue[1:]
	updated, _ = m.handleStatus(statusMsg{status: st})
	m = updated.(model)
	if it, _ := m.selectedItem(); it.job.URL != "https://b.com" || m.cursor != 1 {
		t.Errorf("after a.com left the queue: cursor %d, selected %+v", m.cursor, it)
	}
}

func TestBuildErrorIsSelected(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(model)
	m.status.Queue = busyStatus().Queue
	m.building = true
	m.syncCursor()
	m = press(t, m, "esc", "down", "down")
	updated, _ = m.handleBuild(buildMsg{done: true, err: errors.New("no space left")})
	m = updated.(model)
	if it, _ := m.selectedItem(); it.kind != itemCurrent {
		t.Errorf("selected %+v after the build failed, want the error", it)
	}
	m = press(t, m, "enter")
	if m.screen != screenLog || !m.logFor.build {
		t.Errorf("enter on the error: screen %d, log %+v", m.screen, m.logFor)
	}
}

func TestPasteWaitsForConfirmation(t *testing.T) {
	m := testModel(t)
	m = press(t, m, "esc")
	m.confirm = &confirmation{prompt: "Really?", yes: func(*model) tea.Cmd { return nil }}
	updated, _ := m.Update(tea.PasteMsg{Content: "https://example.com"})
	m = updated.(model)
	if m.inputFocused || m.input.Value() != "" {
		t.Errorf("paste during a confirmation: focused %v, input %q", m.inputFocused, m.input.Value())
	}
	m.confirm = nil
	updated, _ = m.Update(tea.PasteMsg{Content: "https://example.com"})
	m = updated.(model)
	if !m.inputFocused || m.input.Value() != "https://example.com" {
		t.Errorf("paste: focused %v, input %q", m.inputFocused, m.input.Value())
	}
}

// The header keeps the same height as the selection, focus and server
// change, so what's under it doesn't jump around.
func TestHeaderHeightStable(t *testing.T) {
	for _, w := range []int{120, 100, 80, 60, 40} {
		m := testModel(t)
		updated, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
		m = updated.(model)
		m.status = busyStatus()
		m.crawls = testCrawls()
		m.syncCursor()
		want := m.headerHeight()
		check := func(what string) {
			t.Helper()
			if got := m.headerHeight(); got != want {
				t.Errorf("width %d, %s: header %d rows, want %d", w, what, got, want)
			}
		}
		m.blurInput()
		check("list")
		m.moveCursor(-100)
		for i := range len(m.items()) {
			check("item " + strconv.Itoa(i))
			m.status.Server.Running = !m.status.Server.Running
			check("item " + strconv.Itoa(i) + ", server toggled")
			m.moveCursor(1)
		}
	}
}

func TestTruncateStart(t *testing.T) {
	for _, c := range []struct {
		in    string
		width int
		want  string
	}{
		{"/home/me/crawls/2026-12-11T105303-example.net", 100, "/home/me/crawls/2026-12-11T105303-example.net"},
		{"/home/me/crawls/2026-12-11T105303-example.net", 31, "…/2026-12-11T105303-example.net"},
		{"/home/me/crawls/a", 0, "/home/me/crawls/a"},
	} {
		if got := truncateStart(c.in, c.width); got != c.want || (c.width > 0 && lipgloss.Width(got) > c.width) {
			t.Errorf("truncateStart(%q, %d) = %q, want %q", c.in, c.width, got, c.want)
		}
	}
}

// The version is on the settings screen, not in the header.
func TestVersionOnSettings(t *testing.T) {
	for _, w := range []int{100, 60} {
		m := testModel(t)
		m.version = "v2.0.0-test"
		updated, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
		m = updated.(model)
		if header := ansi.Strip(m.viewHeader()); strings.Contains(header, "v2.0.0-test") {
			t.Errorf("width %d: version in the header:\n%s", w, header)
		}
		m.openSettings()
		view := ansi.Strip(m.View().Content)
		if !strings.Contains(view, "Toolkit version v2.0.0-test") || !strings.Contains(view, ".env") {
			t.Errorf("width %d: settings don't show the version and file:\n%s", w, view)
		}
	}
}

func TestReviewFixes(t *testing.T) {
	newModel := func(w, h int) model {
		m := testModel(t)
		updated, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		m = updated.(model)
		m.status = busyStatus()
		m.crawls = testCrawls()
		m.syncCursor()
		return press(t, m, "esc")
	}

	// q on a question says no.
	m := press(t, newModel(100, 30), "G", "d")
	if m.confirm == nil {
		t.Fatal("x on a crawl doesn't ask")
	}
	if m = press(t, m, "q"); m.confirm != nil {
		t.Errorf("q doesn't say no to deleting")
	}

	// While the app is busy, keys that change things wait; others don't.
	m = newModel(100, 30)
	m.busy = "Starting the server"
	m.cursor = slices.IndexFunc(m.items(), func(it item) bool { return it.kind == itemServer })
	m.syncCursor()
	if next, _ := m.handleKey(keyPress("enter")); next.(model).confirm != nil {
		t.Errorf("enter on the server while busy asked to start it")
	}
	if m = press(t, m, "G", "d"); m.confirm != nil {
		t.Errorf("x while busy asked to delete")
	}
	if m = press(t, m, "s"); m.screen != screenSettings {
		t.Errorf(", while busy didn't open the settings")
	}

	// enter on a crawl's screen stays there.
	m = press(t, newModel(100, 30), "G", "enter")
	if m.screen != screenLog {
		t.Fatalf("enter didn't open the crawl")
	}
	if m = press(t, m, "enter"); m.screen != screenLog {
		t.Errorf("enter left the crawl's screen")
	}

	// The settings' help shows in a short window.
	m = newModel(60, 18)
	m.openSettings()
	for range config.Settings {
		view := ansi.Strip(m.View().Content)
		if !strings.Contains(view, "Default: ") {
			t.Errorf("setting %d: no help in a short window:\n%s", m.settingCursor, view)
			break
		}
		m = press(t, m, "down")
	}
}

func TestBreadcrumbs(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(model)
	m.status = busyStatus()
	m.crawls = testCrawls()
	m.syncCursor()
	m = press(t, m, "esc", "G", "up", "enter") // example.org
	site := toolkit.SiteName(m.logFor.title)
	if site != "example.org" {
		t.Fatalf("opened %q", m.logFor.id)
	}
	header := func() string { return ansi.Strip(strings.Split(m.viewHeader(), "\n")[1]) }

	// A crawl's screen names the crawl, in plain text after the bold label.
	if !strings.Contains(header(), "Site Archiving Toolkit  ›  Crawl "+site) {
		t.Errorf("crawl's header: %q", header())
	}
	if want := m.styles.heading.Render("Crawl") + " " + m.styles.text.Render(site); !strings.Contains(m.viewHeader(), want) {
		t.Errorf("the crawl's name isn't plain text after a bold label")
	}

	// Settings opened from there show the way back, and clicking it goes back.
	m = press(t, m, "s")
	if !strings.Contains(header(), "Crawl "+site+"  ›  Settings") {
		t.Errorf("settings' header: %q", header())
	}
	crumbAt := func(to int) func(zone) bool {
		return func(z zone) bool { return z.kind == zoneCrumb && z.idx == to }
	}
	if m = click(t, m, crumbAt(crumbCrawl)); m.screen != screenLog {
		t.Errorf("clicking the crawl's crumb: screen %d", m.screen)
	}
	if m = click(t, m, crumbAt(crumbHome)); m.screen != screenHome {
		t.Errorf("clicking the app's name: screen %d", m.screen)
	}
	m = press(t, m, "s")
	if m = click(t, m, crumbAt(crumbHome)); m.screen != screenHome {
		t.Errorf("clicking the app's name on the settings: screen %d", m.screen)
	}

	// A long name is cut short to fit.
	m = press(t, m, "G", "enter")
	for w, want := range map[int]string{100: "  ›  Crawl longlonglong", 80: "  ›  Crawl longlong", 50: "  ›  Crawl longlonglo…"} {
		updated, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
		m = updated.(model)
		if h := header(); lipgloss.Width(h) != m.contentWidth() || !strings.HasPrefix(h, "Site Archiving Toolkit"+want) {
			t.Errorf("width %d: header %q", w, h)
		}
	}
}

// shift+enter starts a new line where the terminal can tell it from enter,
// and the button says so.
func TestShiftEnter(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(model)
	// New lines have no button, to keep the buttons simple.
	if got := buttonKeys(m.buttons()); got != "esc enter ctrl+c" {
		t.Errorf("box buttons: %s", got)
	}
	m = press(t, m, "a")
	for _, k := range []string{"shift+enter", "alt+enter"} {
		next, _ := m.handleKey(keyPress(k))
		m = next.(model)
	}
	m = press(t, m, "b")
	if got := m.input.Value(); got != "a\n\nb" {
		t.Errorf("box holds %q", got)
	}
}

// The middle buttons share the top row with the corners only if they all
// fit there.
func TestMiddleRowsAllOrNothing(t *testing.T) {
	m := testModel(t)
	sets := map[string][]button{"box": m.boxButtons()}
	for _, kind := range []itemKind{itemCurrent, itemQueued, itemServer, itemServing, itemCrawl} {
		for _, mode := range []serverMode{serverOff, serverAll, serverOne} {
			sets[fmt.Sprintf("list %d %d", kind, mode)] = m.listButtons(item{kind: kind}, true, mode)
		}
	}
	sets["crawl"] = servableButtons("Serve only this")
	for name, buttons := range sets {
		var middle []string
		for _, b := range buttons {
			if b != groupBreak && !cornerLeft(b) && !cornerRight(b) {
				middle = append(middle, keyLabel(b.key)+" "+b.label)
			}
		}
		for w := 46; w <= 130; w++ {
			rows := m.buttonRows(w, "", buttons)
			top := ansi.Strip(rows[0])
			on := 0
			for _, b := range middle {
				if strings.Contains(top, " "+b+" ") {
					on++
				}
			}
			if on != 0 && on != len(middle) {
				t.Errorf("%s at width %d: %d of %d middle buttons on the top row: %q", name, w, on, len(middle), top)
			}
		}
	}
}

// Taking the server's password away says so.
func TestRemovePasswordMessage(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(model)
	setting, _ := config.Lookup(config.ServerPassword)
	for i, s := range config.Settings {
		if s.Key == config.ServerPassword {
			m.settingCursor = i
		}
	}
	m.screen = screenSettings
	for _, step := range []struct {
		do   func()
		want string
	}{
		{func() { m.saveSetting(setting, "hunter2") }, "Saved Server password"},
		{func() { m.saveSetting(setting, "") }, "Removed Server password"},
		{func() { m.saveSetting(setting, "hunter2") }, "Saved Server password"},
		{func() { m = press(t, m, "r") }, "Removed Server password"},
	} {
		step.do()
		if m.flash != step.want {
			t.Errorf("flash %q, want %q", m.flash, step.want)
		}
	}
}

func TestListTopAndBoxKeys(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(model)
	m.status = busyStatus()
	m.crawls = testCrawls()
	m.syncCursor()
	m = press(t, m, "esc")
	if m.inputFocused || m.cursor != 0 {
		t.Fatalf("not at the top of the list")
	}
	if m = press(t, m, "k"); m.inputFocused || m.cursor != 0 {
		t.Errorf("k at the top of the list: focused %v, cursor %d", m.inputFocused, m.cursor)
	}
	if m = press(t, m, "up"); !m.inputFocused {
		t.Errorf("↑ at the top of the list didn't go to the box")
	}
	for _, k := range []string{"a", "i", "o"} {
		m = press(t, m, "esc", "j", k)
		if !m.inputFocused || m.input.Value() != "" {
			t.Errorf("%s: focused %v, box %q", k, m.inputFocused, m.input.Value())
		}
	}
	m = press(t, m, "esc")
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Click here or press esc to add sites") || strings.Contains(view, "press a") {
		t.Errorf("hint:\n%s", view)
	}
}

func TestShortcuts(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(model)
	m.status = busyStatus()
	m.crawls = testCrawls()
	m.syncCursor()

	// While typing, ? is a ?.
	m = press(t, m, "?")
	if m.help || m.input.Value() != "?" {
		t.Fatalf("? in the box: help %v, box %q", m.help, m.input.Value())
	}
	m.input.SetValue("")

	// Anywhere else it shows the shortcuts, and esc goes back to the screen.
	m = press(t, m, "esc", "G", "enter", "?")
	if !m.help || buttonKeys(m.buttons()) != "esc q" {
		t.Fatalf("? on a crawl's screen: help %v, buttons %s", m.help, buttonKeys(m.buttons()))
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"Keyboard shortcuts", "Clear the queue", "These shortcuts", "Update the crawler"} {
		if !strings.Contains(view, want) {
			t.Errorf("shortcuts are missing %q:\n%s", want, view)
		}
	}
	if m = press(t, m, "esc"); m.help || m.screen != screenLog {
		t.Errorf("esc: help %v, screen %d", m.help, m.screen)
	}
	m = press(t, m, "s", "?")
	if !m.help {
		t.Errorf("? on the settings didn't show the shortcuts")
	}
	m = press(t, m, "?")
	if m.help || m.screen != screenSettings {
		t.Errorf("? again: help %v, screen %d", m.help, m.screen)
	}
	m = press(t, m, "?")
	if _, cmd := m.handleKey(keyPress("q")); cmd == nil || cmd() != tea.Quit() {
		t.Errorf("q on the shortcuts doesn't quit")
	}

	// In a small window they scroll, and every line fits.
	for _, size := range [][2]int{{50, 15}, {60, 24}, {100, 30}, {160, 40}} {
		updated, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m = updated.(model)
		m.helpOffset = 0
		first := ansi.Strip(m.viewHelp(m.bodyHeight()))
		m = press(t, m, "G")
		last := ansi.Strip(m.viewHelp(m.bodyHeight()))
		if len(m.helpLines()) > m.bodyHeight() && first == last {
			t.Errorf("%v: G didn't scroll", size)
		}
		for _, l := range strings.Split(ansi.Strip(m.View().Content), "\n") {
			if lipgloss.Width(l) > size[0] {
				t.Errorf("%v: line too wide: %q", size, l)
			}
		}
	}
}

// The list scrolls so the selected item shows, all of it (what the server
// serves has its link under it).
func TestListScrollsPastTheLink(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 16})
	m = updated.(model)
	m.status = busyStatus()
	m.crawls = testCrawls()
	m.blurInput()
	updated, _ = m.Update(doneMsg{server: &toolkit.ServerState{Running: true, Dir: m.cfg.Dir, All: true}})
	m = updated.(model)
	serving := slices.IndexFunc(m.items(), func(it item) bool { return it.kind == itemServing })
	for i := range m.items() {
		m.moveCursor(i - m.cursor)
		view := ansi.Strip(m.View().Content)
		// The server's status has a highlight but no marker.
		shown := strings.Contains(view, "▸ ") || (i == serving-1 && strings.Contains(view, "Server status: up"))
		if m.cursor != i || !shown {
			t.Errorf("item %d isn't on screen:\n%s", i, view)
		}
		if i == serving && !strings.Contains(view, "http://localhost/") {
			t.Errorf("the server's link isn't on screen:\n%s", view)
		}
	}
}

// s opens the settings (and closes them again), and d deletes; , no longer
// does anything.
func TestSettingsAndDeleteKeys(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(model)
	m.crawls = testCrawls()
	m.syncCursor()
	m = press(t, m, "esc", "G")
	if m = press(t, m, ","); m.screen != screenHome || m.confirm != nil {
		t.Errorf(",: screen %d, asked %+v", m.screen, m.confirm)
	}
	if m = press(t, m, "d"); m.confirm == nil || !strings.HasPrefix(m.confirm.prompt, "Delete ") {
		t.Errorf("d: asked %+v", m.confirm)
	}
	m = press(t, m, "n")
	rows := ansi.Strip(strings.Join(m.buttonRowsNow(), "\n"))
	if got := buttonKeys(m.buttons()); got != "esc enter d s q" || !strings.Contains(rows, "d Delete") || !strings.Contains(rows, "s Settings") {
		t.Errorf("buttons: %s\n%s", got, rows)
	}
	queued := ansi.Strip(strings.Join(m.buttonRows(96, "", m.listButtons(item{kind: itemQueued}, true, serverOff)), "\n"))
	if !strings.Contains(queued, "d Remove   x Clear queue") {
		t.Errorf("a queued site's buttons: %s", queued)
	}
	if m = press(t, m, "s"); m.screen != screenSettings {
		t.Fatalf("s didn't open the settings")
	}
	if m = press(t, m, "s"); m.screen != screenHome {
		t.Errorf("s on the settings didn't close them")
	}
}

// The queue is the crawl in progress and the sites waiting, under one
// heading, and clearing it stops the crawl in progress too.
func TestQueue(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = updated.(model)
	m.status = busyStatus()
	m.crawls = testCrawls()
	m.blurInput()
	screen := func() string { return ansi.Strip(m.View().Content) }
	view := screen()
	at := []int{strings.Index(view, "\n  Queue  5"), strings.Index(view, "Crawling https://example.com/"),
		strings.Index(view, "5 of 20 pages"), strings.Index(view, "https://a.com"), strings.Index(view, "https://d.com"),
		strings.Index(view, "\n  Server status: down"), strings.Index(view, "\n  Finished crawls")}
	if !slices.IsSorted(at) || at[0] < 0 || strings.Contains(view, "Waiting") {
		t.Errorf("the queue isn't one part of the list, in order (%v):\n%s", at, view)
	}
	if got := buttonKeys(m.buttons()); got != "esc enter d x s q" {
		t.Errorf("the crawl in progress's buttons: %s", got)
	}

	// clears asks to clear the queue, and checks the question.
	clears := func(want string) {
		t.Helper()
		m = press(t, m, "x")
		if m.confirm == nil || m.confirm.prompt != want {
			t.Errorf("x asked %+v, want %q", m.confirm, want)
		}
		m = press(t, m, "n")
	}
	url := m.status.Current.URL
	clears("Stop crawling " + url + " and remove 4 waiting sites from the queue?")
	m = press(t, m, "x")
	next, cmd := m.handleKey(keyPress("y"))
	if cmd == nil || next.(model).busy != "Clearing the queue" {
		t.Errorf("yes to clearing the queue: busy %q", next.(model).busy)
	}
	m = press(t, m, "n")
	m.status.Queue = nil
	clears("Stop crawling " + url + "?")
	m.status = busyStatus()
	m.status.Current, m.status.Queue = nil, m.status.Queue[:2]
	clears("Remove all 2 waiting sites from the queue?")

	// An empty queue says so.
	m.status.Queue, m.status.RunnerRunning = nil, false
	m.syncCursor()
	if m = press(t, m, "x"); m.confirm != nil || m.flash != "Nothing is in the queue" {
		t.Errorf("x with nothing in the queue: asked %+v, flash %q", m.confirm, m.flash)
	}
	view = screen()
	lines := strings.Split(view, "\n")
	i := slices.IndexFunc(lines, func(l string) bool { return strings.TrimSpace(l) == "Queue" })
	if i < 0 || i+1 >= len(lines) || strings.TrimSpace(lines[i+1]) != "Nothing is being crawled" {
		t.Errorf("empty queue:\n%s", view)
	}
}
