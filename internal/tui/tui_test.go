package tui

import (
	"context"
	"errors"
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
		Server:        toolkit.ServerState{Running: true, Port: 8080},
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

	states := map[string]model{"idle": base, "busy": busy, "building": building, "failed": failed, "noDocker": noDocker, "confirm": confirming}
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
	m = press(t, m, "a", "q", ",")
	if !m.inputFocused || m.input.Value() != "aq," {
		t.Fatalf("typing: box focused %v, input %q", m.inputFocused, m.input.Value())
	}
	m = press(t, m, "esc")
	if m.inputFocused || m.screen != screenHome {
		t.Fatalf("esc: box focused %v, screen %d", m.inputFocused, m.screen)
	}
	m = press(t, m, "a")
	if !m.inputFocused || m.input.Value() != "aq," {
		t.Errorf("a: box focused %v, input %q (text should be kept)", m.inputFocused, m.input.Value())
	}
	m = press(t, m, "esc", ",")
	if m.screen != screenSettings {
		t.Errorf(",: screen %d", m.screen)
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

	// The crawl in progress, 4 waiting sites, and 3 finished crawls (the
	// crawl in progress isn't listed again with them).
	items := m.items()
	if len(items) != 8 || items[0].kind != itemCurrent || items[1].kind != itemQueued || items[5].kind != itemCrawl {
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
	m = press(t, m, "enter", "x")
	if m.screen != screenHome || m.confirm == nil || !strings.Contains(m.confirm.prompt, "Delete") {
		t.Errorf("x on a crawl should ask to delete it: screen %d, %+v", m.screen, m.confirm)
	}
}

func TestHelpKeepsLastHint(t *testing.T) {
	s := newStyles(true)
	line := ansi.Strip(s.helpFit(30, "enter", "log", "x", "delete", "a", "add sites", "q", "quit"))
	if line != "enter log · x delete · q quit" {
		t.Errorf("got %q", line)
	}
	if line := ansi.Strip(s.helpFit(0, "a", "add", "q", "quit")); line != "a add · q quit" {
		t.Errorf("no limit: got %q", line)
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
