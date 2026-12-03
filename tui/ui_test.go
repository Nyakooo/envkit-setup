package main

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestStartupAndUpdatePlans(t *testing.T) {
	m := newModel(context.Background(), t.TempDir(), "26.04")
	if m.Init() == nil || m.remaining != len(catalog) || !strings.Contains(m.View(), "检查中") {
		t.Fatal("startup did not populate the loading list")
	}
	m.rows[0] = result{current: "1.0.0", next: "1.1.0", update: true}
	m.rows[2] = result{current: "1.0.0", next: "1.1.0", update: true}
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
	if len(m.pending) != 1 || m.pending[0] != 0 {
		t.Fatal("single update should target the cursor")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if len(m.pending) != 0 || m.busy {
		t.Fatal("Escape should discard the plan")
	}
	m.remaining = 0
	m.prepare(true)
	if len(m.pending) != 2 || m.pending[0] != 0 || m.pending[1] != 2 {
		t.Fatal("batch should include all available updates")
	}
}

func TestUpdateClickTargets(t *testing.T) {
	m := newModel(context.Background(), t.TempDir(), "26.04")
	m.rows[0] = result{update: true}
	m.rows[1] = result{update: true}
	click := func(x, y int) {
		m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	}
	click(2, 5)
	if m.cursor != 1 || len(m.pending) != 0 {
		t.Fatal("clicking a row should only move the cursor")
	}
	name, version := m.columnWidths()
	click(1+name+2*version, 5)
	if len(m.pending) != 1 || m.pending[0] != 1 {
		t.Fatal("the row update button should open a single-item plan")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.itemDetails || len(m.pending) != 0 {
		t.Fatal("Enter should open item details")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.rows[3] = result{update: true}
	m.cursor = 3
	m.Update(tea.KeyMsg{Type: tea.KeySpace})
	click(2, m.footerY())
	if !m.authorizing || len(m.pending) != 1 || m.pending[0] != 3 {
		t.Fatal("batch click should start the selected update")
	}
}
