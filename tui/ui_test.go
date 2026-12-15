package main

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestStartupAndUpdatePlans(t *testing.T) {
	m := newModel(context.Background(), t.TempDir(), "26.04")
	if m.Init() == nil || m.remaining != len(catalog) || !strings.Contains(m.View(), "检查中") {
		t.Fatal("startup did not populate the loading list")
	}
	first, third := m.order[0], m.order[2]
	m.rows[first] = result{current: "1.0.0", next: "1.1.0", update: true}
	m.rows[third] = result{current: "1.0.0", next: "1.1.0", update: true}
	m.prepare(true)
	if len(m.pending) != 0 {
		t.Fatal("batch should wait for the complete scan")
	}
	m.prepare(false)
	if len(m.pending) != 0 {
		t.Fatal("single update should wait for the complete scan")
	}
	m.remaining = 0
	m.prepare(false)
	if len(m.pending) != 1 || m.pending[0] != first {
		t.Fatal("single update should target the cursor")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if len(m.pending) != 0 || m.busy {
		t.Fatal("Escape should discard the plan")
	}
	m.remaining = 0
	m.prepare(true)
	if len(m.pending) != 2 || !slices.Contains(m.pending, first) || !slices.Contains(m.pending, third) {
		t.Fatal("batch should include all available updates")
	}
}

func TestUpdateClickTargets(t *testing.T) {
	m := newModel(context.Background(), t.TempDir(), "26.04")
	second := m.order[1]
	m.rows[second] = result{update: true}
	click := func(x, y int) {
		m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	}
	click(2, 6)
	if m.cursor != 1 || len(m.pending) != 0 {
		t.Fatal("clicking a row should only move the cursor")
	}
	name, version := m.columnWidths()
	click(1+name+2*version, 6)
	if len(m.pending) != 1 || m.pending[0] != second {
		t.Fatal("the row update button should open a single-item plan")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.itemDetails || len(m.pending) != 0 {
		t.Fatal("Enter should open item details")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	packageRow := slices.IndexFunc(m.order, func(i int) bool { return catalog[i].pkg == "ai-quota" })
	packageIndex := m.order[packageRow]
	m.rows[packageIndex] = result{update: true}
	m.cursor = packageRow
	m.Update(tea.KeyMsg{Type: tea.KeySpace})
	click(2, 1)
	if !m.authorizing || len(m.pending) != 1 || m.pending[0] != packageIndex {
		t.Fatal("batch click should start the selected update")
	}
}

func TestSoftwareOrderAndHalfPageKeys(t *testing.T) {
	m := newModel(context.Background(), t.TempDir(), "26.04")
	order := slices.Clone(m.order)
	names := make([]string, len(order))
	for row, index := range order {
		names[row] = strings.ToLower(catalog[index].name)
	}
	if !slices.IsSorted(names) || softwareNameKey("z") >= softwareNameKey("0") || softwareNameKey("0") >= softwareNameKey("9") {
		t.Fatalf("software order: %v", names)
	}
	m.remaining = 1
	m.Update(checked{index: order[len(order)-1], result: result{update: true}})
	if !slices.Equal(m.order, order) {
		t.Fatal("a completed scan changed the software order")
	}
	half := m.visibleRows() / 2
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if m.cursor != half {
		t.Fatalf("Ctrl+D moved to %d, want %d", m.cursor, half)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	if m.cursor != 0 {
		t.Fatalf("Ctrl+U moved to %d, want 0", m.cursor)
	}
}

func TestVimSoftwareSearch(t *testing.T) {
	m := newModel(context.Background(), t.TempDir(), "26.04")
	key := func(kind tea.KeyType) { m.Update(tea.KeyMsg{Type: kind}) }
	typeText := func(text string) { m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)}) }
	name := func() string { return catalog[m.order[m.cursor]].name }

	typeText("/")
	typeText("DOCKER")
	key(tea.KeySpace)
	typeText("C")
	if name() != "Docker CE" || !strings.Contains(m.View(), "/DOCKER C") {
		t.Fatalf("incremental search selected %q or prompt missing", name())
	}
	key(tea.KeyEnter)
	if m.searching || m.itemDetails {
		t.Fatal("Enter should confirm search without opening details")
	}
	typeText("n")
	if name() != "Docker CLI" {
		t.Fatalf("next match: %q", name())
	}
	typeText("N")
	if name() != "Docker CE" {
		t.Fatalf("previous match: %q", name())
	}
	typeText("N")
	if name() != "Docker Compose" {
		t.Fatalf("previous match should wrap: %q", name())
	}

	typeText("/")
	typeText("wowtype")
	if name() != "WowType" || m.cursor >= m.offset+m.visibleRows() {
		t.Fatalf("search should scroll to WowType, selected %q", name())
	}
	key(tea.KeyEsc)
	if name() != "Docker Compose" || m.searching {
		t.Fatalf("Escape should restore selection, selected %q", name())
	}
	typeText("n")
	if name() != "Docker CE" {
		t.Fatalf("cancel should preserve the previous search, selected %q", name())
	}

	typeText("/")
	typeText("q不存在")
	key(tea.KeyBackspace)
	if m.searchInput != "q不存" {
		t.Fatalf("Backspace should remove a full rune, got %q", m.searchInput)
	}
	key(tea.KeyEnter)
	if name() != "Docker CE" || !strings.Contains(m.View(), "未找到软件") {
		t.Fatal("no match should leave the selection in place and show feedback")
	}
}

func TestVimFirstAndLastSoftware(t *testing.T) {
	m := newModel(context.Background(), t.TempDir(), "26.04")
	typeText := func(text string) { m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)}) }
	last := len(m.order) - 1

	typeText("G")
	if m.cursor != last || m.cursor >= m.offset+m.visibleRows() {
		t.Fatal("G should select and reveal the last row")
	}
	typeText("g")
	if m.cursor != last {
		t.Fatal("a single g should leave the cursor in place")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	typeText("g")
	if m.cursor != last-1 {
		t.Fatal("another navigation key should cancel the pending g")
	}
	typeText("g")
	if m.cursor != 0 || m.offset != 0 {
		t.Fatal("consecutive g keys should return to the start")
	}
	typeText("G")
	typeText("gg")
	if m.cursor != 0 {
		t.Fatal("gg delivered in one key event should also return to the start")
	}
	typeText("/")
	typeText("gg")
	typeText("G")
	if !m.searching || m.searchInput != "ggG" {
		t.Fatalf("search should receive g as text, got %q", m.searchInput)
	}
}

func TestTopShortcuts(t *testing.T) {
	m := newModel(t.Context(), t.TempDir(), "26.04")
	m.height = 13
	shortcuts := func() string {
		t.Helper()
		lines := strings.Split(m.View(), "\n")
		if len(lines) != m.height {
			t.Fatalf("want %d rows, got %d:\n%s", m.height, len(lines), m.View())
		}
		for _, line := range lines[:2] {
			if ansi.StringWidth(line) > m.width {
				t.Fatalf("line exceeds %d columns: %s", m.width, line)
			}
		}
		t.Log(lines[1])
		return ansi.Strip(lines[1])
	}
	for _, width := range []int{42, 80, 120} {
		m.width = width
		bar := shortcuts()
		m.remaining = 1
		if scanning := shortcuts(); scanning != bar {
			t.Fatalf("scan moved shortcuts at %d columns: %q vs %q", width, scanning, bar)
		}
		m.remaining = 0
		if width >= 80 && !strings.Contains(bar, "Enter 详情") {
			t.Fatalf("missing details shortcut: %s", bar)
		}
		if !strings.Contains(bar, "r 重查状态") || !strings.Contains(bar, "R 刷新 APT 索引") {
			t.Fatalf("missing refresh shortcuts at width %d: %s", width, bar)
		}
	}
	m.searching = true
	m.searchInput = strings.Repeat("软件", 40)
	if bar := shortcuts(); !strings.Contains(bar, "Esc/Ctrl+C 取消") {
		t.Fatalf("missing search controls: %s", bar)
	}
	m.searching = false
	m.remaining = 1
	for _, x := range []int{0, recheckX, refreshX} {
		_, cmd := m.Update(tea.MouseMsg{X: x, Y: 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		if cmd != nil || m.console != nil || m.forceRefresh {
			t.Fatalf("disabled shortcut at %d accepted click", x)
		}
	}
	m.console = &console{title: "刷新 APT 索引"}
	if bar := shortcuts(); !strings.Contains(bar, "Esc 返回") || strings.Contains(bar, "R 刷新") {
		t.Fatalf("unexpected console shortcuts: %s", bar)
	}
}

func TestCompactShortcutHelp(t *testing.T) {
	m := newModel(t.Context(), t.TempDir(), "26.04")
	m.width, m.height = 42, 13
	m.Update(tea.KeyMsg{Type: tea.KeyF1})
	view := m.View()
	t.Log("\n" + view)
	if strings.Count(view, "\n")+1 > m.height {
		t.Fatal("help exceeds minimum terminal height")
	}
	for _, key := range []string{"h/l", "PgUp/PgDn", "F1", "F2", "F3", "Ctrl+C", "R 刷新 APT 索引"} {
		if !strings.Contains(view, key) {
			t.Errorf("missing %s", key)
		}
	}
}
