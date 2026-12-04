//go:build js && wasm

package main

import (
	"reflect"
	"syscall/js"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// The page sends Bubble Tea v1 integers: actions press=0, release=1,
// motion=2; buttons none=0, left=1, middle=2, right=3, wheel up/down=4/5.
func TestMouseMsgDecodesV1Values(t *testing.T) {
	tests := []struct {
		name                 string
		action, button, x, y int
		alt, ctrl, shift     bool
		want                 tea.MouseMsg
	}{
		{"left press", 0, 1, 3, 4, false, false, false, tea.MouseClickMsg{X: 3, Y: 4, Button: tea.MouseLeft}},
		{"right press", 0, 3, 1, 1, false, false, false, tea.MouseClickMsg{X: 1, Y: 1, Button: tea.MouseRight}},
		{"release", 1, 0, 5, 6, false, false, false, tea.MouseReleaseMsg{X: 5, Y: 6, Button: tea.MouseNone}},
		{"drag", 2, 1, 7, 8, false, false, false, tea.MouseMotionMsg{X: 7, Y: 8, Button: tea.MouseLeft}},
		{"hover", 2, 0, 7, 8, false, false, false, tea.MouseMotionMsg{X: 7, Y: 8}},
		{"wheel up", 0, 4, 2, 2, false, false, false, tea.MouseWheelMsg{X: 2, Y: 2, Button: tea.MouseWheelUp}},
		{"wheel down", 0, 5, 2, 2, false, false, false, tea.MouseWheelMsg{X: 2, Y: 2, Button: tea.MouseWheelDown}},
		{"modifiers", 0, 1, 0, 0, true, true, true, tea.MouseClickMsg{Button: tea.MouseLeft, Mod: tea.ModAlt | tea.ModCtrl | tea.ModShift}},
		{"unknown button", 0, 99, 0, 0, false, false, false, tea.MouseClickMsg{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mouseMsg(tt.action, tt.button, tt.x, tt.y, tt.alt, tt.ctrl, tt.shift)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("mouseMsg = %#v, want %#v", got, tt.want)
			}
		})
	}
}

// Bubble Tea's renderer moves the cursor down with "\n" and assumes the
// cursor also returns to column 0, but the page's terminal treats "\n" as
// a bare line feed. The bridge has to send "\r\n".
func TestOutputSendsCarriageReturnWithEachNewline(t *testing.T) {
	var got []byte
	onOutput := js.FuncOf(func(_ js.Value, args []js.Value) any {
		b := make([]byte, args[0].Length())
		js.CopyBytesToGo(b, args[0])
		got = append(got, b...)
		return nil
	})
	defer onOutput.Release()

	in := "\x1b[1;1Habc\n\ndef\r\nghi"
	n, err := output{onOutput.Value}.Write([]byte(in))
	if err != nil || n != len(in) {
		t.Fatalf("Write = %d, %v; want %d, nil", n, err, len(in))
	}
	if want := "\x1b[1;1Habc\r\n\r\ndef\r\nghi"; string(got) != want {
		t.Fatalf("sent %q, want %q", got, want)
	}
}
