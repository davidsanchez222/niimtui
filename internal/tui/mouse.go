package tui

import (
	"math"
	"time"

	tea "charm.land/bubbletea/v2"

	"niimtui/internal/label"
	"niimtui/internal/render"
)

const (
	minElementWidthMM  = 6.0
	minElementHeightMM = 4.0
	doubleClickWindow  = 500 * time.Millisecond
)

type screenRect struct {
	left   int
	top    int
	right  int
	bottom int
}

type handlePoint struct {
	handle ResizeHandle
	x      int
	y      int
}

// mouseEvent keeps the press/release/motion shape the handlers were written against.
// Bubble Tea v2 reports wheel turns as their own message; they count as presses here,
// as they did in v1, so they still clear selections and never start a drag.
type mouseEvent struct {
	Action mouseAction
	tea.Mouse
}

type mouseAction int

const (
	mousePress mouseAction = iota
	mouseRelease
	mouseMotion
)

func mouseEventFrom(msg tea.MouseMsg) mouseEvent {
	event := mouseEvent{Mouse: msg.Mouse()}
	switch msg.(type) {
	case tea.MouseReleaseMsg:
		event.Action = mouseRelease
	case tea.MouseMotionMsg:
		event.Action = mouseMotion
	}
	return event
}

func (m Model) updateMouse(msg mouseEvent) (tea.Model, tea.Cmd) {
	switch msg.Action {
	case mousePress:
		if msg.Button != tea.MouseLeft {
			return m, nil
		}
		m.SidebarFocused = false
		m.handleMousePressAt(msg, time.Now())
	case mouseMotion:
		if m.Drag.Mode == DragNone {
			return m, nil
		}
		m.handleMouseMotion(msg)
	case mouseRelease:
		if m.Drag.Mode != DragNone {
			label := "move component"
			if m.Drag.Mode == DragResize {
				label = "resize component"
			}
			m.commitHistory(label)
			m.setStatus("Drag complete.")
		}
		m.Drag = DragState{}
	}

	return m, nil
}

func (m *Model) handleMousePress(msg mouseEvent) {
	m.handleMousePressAt(msg, time.Now())
}

func (m *Model) handleMousePressAt(msg mouseEvent, now time.Time) {
	clickedElement, clicked := m.elementAt(msg.X, msg.Y)
	if m.FocusPickerOpen {
		m.FocusPickerOpen = false
	}
	if m.FontPickerOpen {
		m.closeFontPicker()
	}
	if clicked && m.isDoubleClick(clickedElement, msg, now) && isEditableElement(clickedElement) {
		m.SelectedID = clickedElement.ID
		m.Drag = DragState{}
		m.LastClick = ClickState{}
		_ = m.beginEditingSelected()
		return
	}

	if element, ok := m.selectedElement(); ok {
		if handle, ok := m.handleAt(element, msg.X, msg.Y); ok {
			m.Drag = DragState{
				Mode:            DragResize,
				Handle:          handle,
				StartMouseX:     msg.X,
				StartMouseY:     msg.Y,
				OriginalElement: element,
			}
			m.setStatus("Resizing selected element.")
			return
		}
		if m.hitElement(element, msg.X, msg.Y) {
			m.recordClick(element, msg, now)
			m.Drag = DragState{
				Mode:            DragMove,
				StartMouseX:     msg.X,
				StartMouseY:     msg.Y,
				OriginalElement: element,
			}
			m.setStatus("Moving selected element.")
			return
		}
	}

	if clicked {
		element := clickedElement
		m.SelectedID = element.ID
		m.recordClick(element, msg, now)
		m.setStatus("Selected %q.", selectedLabel(element))
		return
	}

	m.SelectedID = ""
	m.LastClick = ClickState{}
	m.setStatus("No selection.")
}

func (m Model) isDoubleClick(element label.Element, msg mouseEvent, now time.Time) bool {
	if m.LastClick.ElementID == "" || m.LastClick.ElementID != element.ID || m.LastClick.At.IsZero() {
		return false
	}
	if now.Sub(m.LastClick.At) > doubleClickWindow {
		return false
	}
	return absInt(msg.X-m.LastClick.X) <= 1 && absInt(msg.Y-m.LastClick.Y) <= 1
}

func (m *Model) recordClick(element label.Element, msg mouseEvent, now time.Time) {
	m.LastClick = ClickState{ElementID: element.ID, X: msg.X, Y: msg.Y, At: now}
}

func isEditableElement(element label.Element) bool {
	return element.Text != nil || element.QR != nil
}

func (m *Model) handleMouseMotion(msg mouseEvent) {
	if m.SelectedID == "" {
		m.Drag = DragState{}
		return
	}

	dxCells := msg.X - m.Drag.StartMouseX
	dyCells := msg.Y - m.Drag.StartMouseY
	dxMM, dyMM := m.Canvas.CellsToMM(dxCells, dyCells)

	updated := m.Drag.OriginalElement
	switch m.Drag.Mode {
	case DragMove:
		updated.XMM = m.Drag.OriginalElement.XMM + dxMM
		updated.YMM = m.Drag.OriginalElement.YMM + dyMM
	case DragResize:
		updated = resizeElement(m.Drag.OriginalElement, m.Drag.Handle, dxMM, dyMM)
	}

	clampElementToDocument(&updated, m.Document)
	m.Document.UpdateElement(updated)
	if m.Drag.Mode == DragMove {
		m.setStatus("Moving: x %.1fmm y %.1fmm", updated.XMM, updated.YMM)
	} else {
		m.setStatus("Resizing: %.1fmm x %.1fmm", updated.WidthMM, updated.HeightMM)
	}
}

func (m Model) elementAt(x, y int) (label.Element, bool) {
	for i := len(m.Document.Elements) - 1; i >= 0; i-- {
		element := m.Document.Elements[i]
		if m.hitElement(element, x, y) {
			return element, true
		}
	}
	return label.Element{}, false
}

func (m Model) hitElement(element label.Element, x, y int) bool {
	r := m.elementScreenRect(element)
	return x >= r.left && x <= r.right && y >= r.top && y <= r.bottom
}

func (m Model) handleAt(element label.Element, x, y int) (ResizeHandle, bool) {
	const handleHitRadius = 1
	for _, point := range m.handlePoints(element) {
		if absInt(x-point.x) <= handleHitRadius && absInt(y-point.y) <= handleHitRadius {
			return point.handle, true
		}
	}
	return HandleNone, false
}

func (m Model) elementScreenRect(element label.Element) screenRect {
	minX := m.Canvas.X + 1
	minY := m.Canvas.Y + 1
	maxX := m.Canvas.X + m.Canvas.Width - 2
	maxY := m.Canvas.Y + m.Canvas.Height - 2
	width := min(max(int(math.Round(element.WidthMM*m.Canvas.CellsPerMMX))-1, 1), max(maxX-minX, 1))
	height := min(max(int(math.Round(element.HeightMM*m.Canvas.CellsPerMMY))-1, 1), max(maxY-minY, 1))
	if height > 2 && height%2 == 1 {
		// Keep an even row span so the side handles sit on the true middle row.
		height--
	}

	left := minX + int(math.Round(element.XMM*m.Canvas.CellsPerMMX))
	top := minY + int(math.Round(element.YMM*m.Canvas.CellsPerMMY))
	left = clampInt(left, minX, maxX-width)
	top = clampInt(top, minY, maxY-height)
	right := left + width
	bottom := top + height

	return screenRect{left: left, top: top, right: right, bottom: bottom}
}

func (m Model) handlePoints(element label.Element) []handlePoint {
	r := m.elementScreenRect(element)
	midX := r.left + (r.right-r.left)/2
	midY := r.top + (r.bottom-r.top)/2
	return []handlePoint{
		{handle: HandleTopLeft, x: r.left, y: r.top},
		{handle: HandleTop, x: midX, y: r.top},
		{handle: HandleTopRight, x: r.right, y: r.top},
		{handle: HandleLeft, x: r.left, y: midY},
		{handle: HandleRight, x: r.right, y: midY},
		{handle: HandleBottomLeft, x: r.left, y: r.bottom},
		{handle: HandleBottom, x: midX, y: r.bottom},
		{handle: HandleBottomRight, x: r.right, y: r.bottom},
	}
}

func (m Model) selectedElement() (label.Element, bool) {
	if m.SelectedID == "" {
		return label.Element{}, false
	}
	return m.Document.ElementByID(m.SelectedID)
}

func clampElementToDocument(element *label.Element, doc label.Document) bool {
	if element == nil {
		return false
	}
	changed := false

	minWidthMM, minHeightMM := minimumElementSize(*element)
	if element.WidthMM < minWidthMM {
		element.WidthMM = minWidthMM
		changed = true
	}
	if element.HeightMM < minHeightMM {
		element.HeightMM = minHeightMM
		changed = true
	}
	if element.WidthMM > doc.WidthMM {
		element.WidthMM = doc.WidthMM
		changed = true
	}
	if element.HeightMM > doc.HeightMM {
		element.HeightMM = doc.HeightMM
		changed = true
	}
	if element.QR != nil && element.WidthMM != element.HeightMM {
		size := math.Min(element.WidthMM, element.HeightMM)
		element.WidthMM = size
		element.HeightMM = size
		changed = true
	}
	if element.XMM < 0 {
		element.XMM = 0
		changed = true
	}
	if element.YMM < 0 {
		element.YMM = 0
		changed = true
	}
	if element.XMM+element.WidthMM > doc.WidthMM {
		element.XMM = math.Max(0, doc.WidthMM-element.WidthMM)
		changed = true
	}
	if element.YMM+element.HeightMM > doc.HeightMM {
		element.YMM = math.Max(0, doc.HeightMM-element.HeightMM)
		changed = true
	}

	return changed
}

func clampInt(v, minValue, maxValue int) int {
	if v < minValue {
		return minValue
	}
	if v > maxValue {
		return maxValue
	}
	return v
}

func resizeElement(original label.Element, handle ResizeHandle, dxMM, dyMM float64) label.Element {
	updated := original
	left := original.XMM
	top := original.YMM
	right := original.XMM + original.WidthMM
	bottom := original.YMM + original.HeightMM

	switch handle {
	case HandleTopLeft:
		left += dxMM
		top += dyMM
	case HandleTop:
		top += dyMM
	case HandleTopRight:
		right += dxMM
		top += dyMM
	case HandleLeft:
		left += dxMM
	case HandleRight:
		right += dxMM
	case HandleBottomLeft:
		left += dxMM
		bottom += dyMM
	case HandleBottom:
		bottom += dyMM
	case HandleBottomRight:
		right += dxMM
		bottom += dyMM
	}
	if original.QR != nil {
		return resizeQRElement(original, handle, left, top, right, bottom)
	}

	proposedWidth := right - left
	minWidthMM, _ := minimumElementSize(updated)
	if proposedWidth < minWidthMM {
		switch handle {
		case HandleTopLeft, HandleLeft, HandleBottomLeft:
			left = right - minWidthMM
		default:
			right = left + minWidthMM
		}
	}
	updated.XMM = left
	updated.YMM = top
	updated.WidthMM = math.Max(minWidthMM, right-left)
	updated.HeightMM = math.Max(minElementHeightMM, bottom-top)
	_, minHeightMM := minimumElementSize(updated)
	if bottom-top < minHeightMM {
		switch handle {
		case HandleTopLeft, HandleTop, HandleTopRight:
			top = bottom - minHeightMM
		default:
			bottom = top + minHeightMM
		}
	}

	updated.XMM = left
	updated.YMM = top
	updated.WidthMM = math.Max(minWidthMM, right-left)
	updated.HeightMM = math.Max(minHeightMM, bottom-top)
	return updated
}

func minimumElementSize(element label.Element) (float64, float64) {
	minWidthMM := minElementWidthMM
	minHeightMM := minElementHeightMM
	if element.QR != nil {
		return 8, 8
	}
	if element.Text == nil {
		return minWidthMM, minHeightMM
	}
	renderMinWidthMM, err := render.MinimumTextWidthMM(element)
	if err == nil && renderMinWidthMM > minWidthMM {
		minWidthMM = renderMinWidthMM
	}
	requiredHeightMM, err := render.RequiredTextHeightMM(element, math.Max(element.WidthMM, minWidthMM))
	if err == nil && requiredHeightMM > minHeightMM {
		minHeightMM = requiredHeightMM
	}
	return minWidthMM, minHeightMM
}

func resizeQRElement(original label.Element, handle ResizeHandle, left, top, right, bottom float64) label.Element {
	updated := original
	minSizeMM, _ := minimumElementSize(original)
	width := math.Max(minSizeMM, math.Abs(right-left))
	height := math.Max(minSizeMM, math.Abs(bottom-top))
	size := math.Max(width, height)
	centerX := original.XMM + original.WidthMM/2
	centerY := original.YMM + original.HeightMM/2

	switch handle {
	case HandleTopLeft:
		left = original.XMM + original.WidthMM - size
		top = original.YMM + original.HeightMM - size
	case HandleTop:
		bottom = original.YMM + original.HeightMM
		top = bottom - size
		left = centerX - size/2
	case HandleTopRight:
		left = original.XMM
		top = original.YMM + original.HeightMM - size
	case HandleLeft:
		right = original.XMM + original.WidthMM
		left = right - size
		top = centerY - size/2
	case HandleRight:
		left = original.XMM
		top = centerY - size/2
	case HandleBottomLeft:
		left = original.XMM + original.WidthMM - size
		top = original.YMM
	case HandleBottom:
		top = original.YMM
		left = centerX - size/2
	case HandleBottomRight:
		left = original.XMM
		top = original.YMM
	}

	updated.XMM = left
	updated.YMM = top
	updated.WidthMM = size
	updated.HeightMM = size
	return updated
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func selectedLabel(element label.Element) string {
	if element.Text != nil && element.Text.Value != "" {
		return element.Text.Value
	}
	if element.QR != nil && element.QR.Value != "" {
		return element.QR.Value
	}
	return element.ID
}
