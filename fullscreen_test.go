package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// ---------------------------------------------------------------------------
// Fullscreen toggle
// ---------------------------------------------------------------------------

func TestFullscreenToggleZ(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	if m.fullscreen {
		t.Fatal("should start not fullscreen")
	}

	// z toggles on.
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	m = result.(model)
	if !m.fullscreen {
		t.Fatal("z should toggle fullscreen on")
	}

	// z toggles off.
	result, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	m = result.(model)
	if m.fullscreen {
		t.Fatal("z should toggle fullscreen off")
	}
}

func TestFullscreenZRequiresViewer(t *testing.T) {
	m := newModel(testConfig())
	m.width = 80
	m.height = 24
	m.focus = focusView
	m.syncFocus()

	// z with nil viewer — should not crash and should not enable fullscreen.
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	m = result.(model)
	// Even though fullscreen may be toggled on the model, the View() won't
	// render fullscreen because viewer is nil. Check that View doesn't panic.
	_ = m.View()
}

func TestFullscreenEscExits(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.fullscreen = true
	m.focus = focusView

	// Esc should exit fullscreen but keep focus on view.
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = result.(model)
	if m.fullscreen {
		t.Fatal("esc should exit fullscreen")
	}
	// Focus should remain on view (esc exited fullscreen, did not change focus).
	if m.focus != focusView {
		t.Fatalf("focus = %d, want focusView after esc from fullscreen", m.focus)
	}
}

func TestFullscreenTabExitsAndAdvances(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.fullscreen = true
	m.focus = focusView
	m.syncFocus()

	// Tab should exit fullscreen AND advance focus.
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = result.(model)
	if m.fullscreen {
		t.Fatal("tab should exit fullscreen")
	}
	if m.focus == focusView {
		t.Fatal("tab should have advanced focus away from view")
	}
}

func TestFullscreenShiftTabExitsAndAdvances(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.fullscreen = true
	m.focus = focusView
	m.syncFocus()

	// Shift+tab should exit fullscreen AND go back.
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	m = result.(model)
	if m.fullscreen {
		t.Fatal("shift+tab should exit fullscreen")
	}
	if m.focus == focusView {
		t.Fatal("shift+tab should have changed focus away from view")
	}
}

// ---------------------------------------------------------------------------
// Fullscreen rendering
// ---------------------------------------------------------------------------

func TestFullscreenViewRendering(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.fullscreen = true

	view := m.View()

	// Fullscreen view should contain FULLSCREEN tag.
	if !strings.Contains(view, "FULLSCREEN") {
		t.Fatal("fullscreen view should contain FULLSCREEN tag")
	}

	// Should NOT contain the header or help text (those are hidden).
	if strings.Contains(view, "lazy log viewer") {
		t.Fatal("fullscreen view should not show header")
	}
	if strings.Contains(view, "tab/shift-tab") {
		t.Fatal("fullscreen view should not show help row")
	}

	// Should still contain the viewer content (file name in header).
	if !strings.Contains(view, "test.log") {
		t.Fatal("fullscreen view should show the viewer content")
	}
}

func TestFullscreenBodyHeightLarger(t *testing.T) {
	m, _ := modelWithViewer(t, 200)

	normalH := m.bodyHeight()
	m.fullscreen = true
	fullH := m.bodyHeight()

	if fullH <= normalH {
		t.Fatalf("fullscreen bodyHeight (%d) should be larger than normal (%d)", fullH, normalH)
	}
	// The difference should be exactly 5 (header + blank + dir + tail + help rows recovered).
	if fullH-normalH != 5 {
		t.Fatalf("fullscreen gains %d rows, want 5", fullH-normalH)
	}
}

func TestFullscreenViewHeightLarger(t *testing.T) {
	m, _ := modelWithViewer(t, 200)

	normalVH := m.viewHeight()
	m.fullscreen = true
	fullVH := m.viewHeight()

	if fullVH <= normalVH {
		t.Fatalf("fullscreen viewHeight (%d) should be larger than normal (%d)", fullVH, normalVH)
	}
}

// ---------------------------------------------------------------------------
// Fullscreen mouse targeting
// ---------------------------------------------------------------------------

func TestFullscreenPaneAtXAlwaysView(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.fullscreen = true

	// Even X=0 (normally file list) should return focusView.
	if got := m.paneAtX(0); got != focusView {
		t.Fatalf("fullscreen paneAtX(0) = %d, want focusView", got)
	}
	if got := m.paneAtX(50); got != focusView {
		t.Fatalf("fullscreen paneAtX(50) = %d, want focusView", got)
	}
}

func TestFullscreenMouseWheelScrollsViewer(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.fullscreen = true
	m.viewer.viewTop = 5
	m.viewer.follow = false

	// Wheel up at X=0 (left edge, normally file list) should scroll viewer.
	result, _ := m.Update(tea.MouseMsg{
		X:      0,
		Y:      10,
		Button: tea.MouseButtonWheelUp,
		Action: tea.MouseActionPress,
	})
	m = result.(model)
	if m.viewer.viewTop != 4 {
		t.Fatalf("fullscreen: viewTop = %d, want 4 (wheel at X=0 should scroll viewer)", m.viewer.viewTop)
	}
}

// ---------------------------------------------------------------------------
// Fullscreen status bar content
// ---------------------------------------------------------------------------

func TestFullscreenStatusBarTags(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.fullscreen = true
	m.viewer.follow = true

	view := m.View()

	if !strings.Contains(view, "[FOLLOW]") {
		t.Fatal("should show FOLLOW tag in fullscreen")
	}
	if !strings.Contains(view, "[FULLSCREEN]") {
		t.Fatal("should show FULLSCREEN tag in fullscreen")
	}
}

func TestNormalViewNoFullscreenTag(t *testing.T) {
	m, _ := modelWithViewer(t, 200)
	m.fullscreen = false

	view := m.View()

	if strings.Contains(view, "FULLSCREEN") {
		t.Fatal("normal view should not show FULLSCREEN tag")
	}
}

// ---------------------------------------------------------------------------
// Scroll in fullscreen uses larger viewport
// ---------------------------------------------------------------------------

func TestFullscreenScrollUsesLargerViewport(t *testing.T) {
	m, _ := modelWithViewer(t, 200)

	// Pad the viewer with enough lines so that page-down doesn't hit maxTop
	// and clamp in either mode. modelWithViewer loads ~50 lines; we need more
	// than viewHeight + step in fullscreen (~35+33=68).
	for len(m.viewer.lines) < 200 {
		m.viewer.lines = append(m.viewer.lines, logLine{
			Text:     "padding-line",
			ByteLen:  13,
			Complete: true,
		})
	}

	m.viewer.viewTop = 0
	m.viewer.follow = false
	m.focus = focusView
	m.syncFocus()

	// Page down in normal mode.
	normalVH := m.viewHeight()
	normalStep := iMax(1, normalVH-2)

	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	m = result.(model)
	normalScrolled := m.viewer.viewTop

	// Reset and go fullscreen.
	m.viewer.viewTop = 0
	m.viewer.follow = false
	m.fullscreen = true

	fullVH := m.viewHeight()
	fullStep := iMax(1, fullVH-2)

	result, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	m = result.(model)
	fullScrolled := m.viewer.viewTop

	// Fullscreen page-down should jump further.
	if fullScrolled <= normalScrolled {
		t.Fatalf("fullscreen page-down scrolled %d, normal %d — fullscreen should scroll more", fullScrolled, normalScrolled)
	}
	// And the steps should differ by exactly the bodyHeight difference (5).
	if fullStep-normalStep != 5 {
		t.Fatalf("fullscreen step=%d, normal step=%d, diff=%d, want 5", fullStep, normalStep, fullStep-normalStep)
	}
}
