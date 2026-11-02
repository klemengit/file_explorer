package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// w closes the inactive pane and gives the active one the full width; w again
// brings the other back where it was.
func TestWTogglesOnePane(t *testing.T) {
	m, _ := selModel(t)
	m.width, m.height = 100, 24
	m.layout()
	m.panes[0].dir = "/somewhere/left"

	m = press(t, m, tea.KeyMsg{Type: tea.KeyTab}, keyRune('w'))
	if !m.single || m.active != 1 {
		t.Fatalf("w from the right pane: single=%v active=%d, want true 1", m.single, m.active)
	}
	if got := m.cur().width; got != m.width-2 {
		t.Errorf("remaining pane width = %d, want the full %d", got, m.width-2)
	}
	if strings.Contains(m.View(), "/somewhere/left") {
		t.Error("the closed pane is still drawn")
	}

	m = press(t, m, keyRune('w'))
	if m.single {
		t.Fatal("second w should bring the pane back")
	}
	if m.panes[0].dir != "/somewhere/left" {
		t.Errorf("the hidden pane lost its directory: %q", m.panes[0].dir)
	}
	if m.panes[0].width+m.panes[1].width != m.width-4 {
		t.Errorf("two panes should split the width: %d + %d", m.panes[0].width, m.panes[1].width)
	}
}

// With one pane there is no other pane to switch to or copy into.
func TestOnePaneDisablesOtherPaneCommands(t *testing.T) {
	m, _ := selModel(t)
	m.width, m.height = 100, 24
	m.single = true
	m.layout()

	if got := press(t, m, tea.KeyMsg{Type: tea.KeyTab}); got.active != 0 {
		t.Error("tab should do nothing with one pane")
	}
	m = press(t, m, keyRune('j'))
	for _, k := range []string{"f5", "f6"} {
		c, ok := commandFor(k)
		if !ok {
			t.Fatalf("%s is not bound", k)
		}
		if c.available(m) {
			t.Errorf("%s should be unavailable with one pane", k)
		}
	}
}
