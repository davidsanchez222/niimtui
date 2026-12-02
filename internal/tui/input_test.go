package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"niimtui/internal/config"
	"niimtui/internal/label"
)

func readyModel(t *testing.T) Model {
	t.Helper()
	m := NewModel(50, 30, "rect", "", PrintConfig{})
	m.Width, m.Height, m.Ready = minTerminalWidth, minTerminalHeight, true
	m.reflow()
	return m
}

func TestPasteAppendsToEditedText(t *testing.T) {
	m := readyModel(t)
	m.addTextElement()
	if !m.beginEditingSelected() {
		t.Fatal("beginEditingSelected() = false, want true")
	}
	before := m.TextBuffer
	updated, _ := m.Update(tea.PasteMsg{Content: "Shelf A"})
	m = updated.(Model)
	element, ok := m.selectedElement()
	if !m.EditingText || m.TextBuffer != before+"Shelf A" || !ok || element.Text == nil || element.Text.Value != before+"Shelf A" {
		t.Fatalf("after paste: editing=%v buffer=%q element=%+v", m.EditingText, m.TextBuffer, element.Text)
	}
}

func TestPasteAppendsToPromptButNotConfirmation(t *testing.T) {
	m := readyModel(t)
	m.Prompt = PromptState{Mode: PromptSaveDesign, Value: "box"}
	updated, _ := m.Update(tea.PasteMsg{Content: " 12"})
	m = updated.(Model)
	if m.Prompt.Value != "box 12" {
		t.Fatalf("prompt value = %q, want %q", m.Prompt.Value, "box 12")
	}

	m.Prompt = PromptState{Mode: PromptOverwriteDesign, Value: "box"}
	updated, _ = m.Update(tea.PasteMsg{Content: "y"})
	m = updated.(Model)
	if m.Prompt.Mode != PromptOverwriteDesign || m.Prompt.Value != "box" {
		t.Fatalf("paste changed a confirmation prompt: %+v", m.Prompt)
	}
}

func TestSpaceTogglesGalleryGroup(t *testing.T) {
	stock := config.LabelPreset{Name: "b1-round", WidthMM: 50, HeightMM: 50, Shape: "round"}
	m := NewModelWithPresets(50, 50, "round", "", PrintConfig{DesignPresets: []config.DesignPreset{{Name: "my box", Document: label.NewDocument(50, 50)}}}, []config.LabelPreset{stock}, stock.Name)
	m.Tab = tabGallery
	m.GalleryIndex = galleryRowIndex(t, m, "b1-round / QR")
	space := tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	updated, _ := m.Update(space)
	m = updated.(Model)
	if !m.GalleryCollapsed[galleryB1] {
		t.Fatal("space did not collapse B1")
	}
	updated, _ = m.Update(space)
	m = updated.(Model)
	if m.GalleryCollapsed[galleryB1] {
		t.Fatal("space did not expand B1")
	}
}

func TestMouseWheelDoesNotSelectOrDrag(t *testing.T) {
	m := readyModel(t)
	m.addTextElement()
	element, ok := m.selectedElement()
	if !ok {
		t.Fatal("expected selected element")
	}
	m.SelectedID = ""
	x, y := elementClickPoint(m, element)
	updated, _ := m.Update(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
	m = updated.(Model)
	if m.SelectedID != "" || m.Drag.Mode != DragNone {
		t.Fatalf("wheel over element: selected=%q drag=%v", m.SelectedID, m.Drag.Mode)
	}

	updated, _ = m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	m = updated.(Model)
	if m.SelectedID != element.ID {
		t.Fatalf("left click selected %q, want %q", m.SelectedID, element.ID)
	}
}
