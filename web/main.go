//go:build js && wasm

// Command web runs the niimtui designer in a browser tab. The page owns the
// terminal emulator and talks to this program through globalThis.niimtui:
//
//	page sets:    cols, rows, onOutput(Uint8Array), onExit(error?)
//	program sets: input(string), resize(cols, rows),
//	              mouse(action, button, x, y, alt, ctrl, shift)
//
// Printing, live image previews and saving to disk are unavailable here; the
// printer is a display-only B1 profile.
package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"syscall/js"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"niimtui/internal/config"
	"niimtui/internal/tui"
)

var demoPrinter = config.PrinterProfile{
	Name:          "b1",
	Model:         "B1",
	Transport:     "ble",
	DeviceName:    "B1-demo",
	DefaultPreset: "b1-50x30",
}

var demoPresets = []config.LabelPreset{
	{Name: "b1-50x30", WidthMM: 50, HeightMM: 30, Shape: "rect", Layout: "qr-title", MarginsMM: 2},
	{Name: "b1-50x50-round", WidthMM: 50, HeightMM: 50, Shape: "round", Layout: "qr-title-subtitle", MarginsMM: 2},
}

// input buffers keystrokes from JS callbacks, which must never block.
type input chan []byte

func (in input) Read(p []byte) (int, error) {
	b, ok := <-in
	if !ok {
		return 0, io.EOF
	}
	return copy(p, b), nil
}

type output struct{ onOutput js.Value }

// Write sends "\r\n" for every bare "\n". Without a TTY, Bubble Tea's
// renderer assumes newlines are mapped to "\r\n", as in a cooked terminal,
// and moves the cursor down with "\n" expecting column 0. The page's
// terminal treats "\n" as a bare line feed, so the frame would drift.
func (o output) Write(p []byte) (int, error) {
	out := make([]byte, 0, len(p)+bytes.Count(p, []byte("\n")))
	for i, b := range p {
		if b == '\n' && (i == 0 || p[i-1] != '\r') {
			out = append(out, '\r')
		}
		out = append(out, b)
	}
	buf := js.Global().Get("Uint8Array").New(len(out))
	js.CopyBytesToJS(buf, out)
	o.onOutput.Invoke(buf)
	return len(p), nil
}

func main() {
	host := js.Global().Get("niimtui")

	keys := make(input, 256)
	model := tui.NewModelWithPresets(50, 30, "rect", "", tui.PrintConfig{
		DiscoveryContext: context.Background(),
		Preferences:      config.Preferences{LivePreview: config.LivePreviewOff},
		// A display-only printer so the sidebar shows the B1 art, roll and
		// margins; connecting reports that printing is unavailable here.
		NewSession: func(string) (tui.PrinterSession, error) {
			return nil, errors.New("printing is unavailable in the browser demo")
		},
		Printers:         []config.PrinterProfile{demoPrinter},
		Printer:          demoPrinter.Name,
		PreferredPrinter: demoPrinter.Name,
		Model:            demoPrinter.Model,
		DeviceName:       demoPrinter.DeviceName,
		Copies:           1,
	}, demoPresets, demoPrinter.DefaultPreset)
	p := tea.NewProgram(model,
		tea.WithInput(keys),
		tea.WithOutput(output{host.Get("onOutput")}),
		// Output is not a TTY, so color detection would fall back to plain text.
		tea.WithColorProfile(colorprofile.TrueColor),
		tea.WithWindowSize(host.Get("cols").Int(), host.Get("rows").Int()),
		tea.WithoutSignalHandler(),
	)

	host.Set("input", js.FuncOf(func(_ js.Value, args []js.Value) any {
		select {
		case keys <- []byte(args[0].String()):
		default: // drop input rather than stall the page
		}
		return nil
	}))
	host.Set("resize", js.FuncOf(func(_ js.Value, args []js.Value) any {
		go p.Send(tea.WindowSizeMsg{Width: args[0].Int(), Height: args[1].Int()})
		return nil
	}))

	// The terminal emulator doesn't encode mouse reports, so the page sends
	// cell coordinates with Bubble Tea v1's action and button values.
	// One goroutine forwards them so press, drag and release stay in order.
	mouse := make(chan tea.MouseMsg, 256)
	go func() {
		for msg := range mouse {
			p.Send(msg)
		}
	}()
	host.Set("mouse", js.FuncOf(func(_ js.Value, args []js.Value) any {
		msg := mouseMsg(args[0].Int(), args[1].Int(), args[2].Int(), args[3].Int(),
			args[4].Bool(), args[5].Bool(), args[6].Bool())
		select {
		case mouse <- msg:
		default: // drop motion rather than stall the page
		}
		return nil
	}))

	_, err := p.Run()
	close(keys)
	if err != nil {
		host.Call("onExit", err.Error())
		return
	}
	host.Call("onExit")
}

// The page's mouse() arguments use Bubble Tea v1's MouseAction and
// MouseButton values, which the site still sends.
const (
	v1ActionPress = iota
	v1ActionRelease
	v1ActionMotion
)

var v1Buttons = []tea.MouseButton{
	tea.MouseNone,
	tea.MouseLeft,
	tea.MouseMiddle,
	tea.MouseRight,
	tea.MouseWheelUp,
	tea.MouseWheelDown,
	tea.MouseWheelLeft,
	tea.MouseWheelRight,
	tea.MouseBackward,
	tea.MouseForward,
	tea.MouseButton10,
	tea.MouseButton11,
}

func mouseMsg(action, button, x, y int, alt, ctrl, shift bool) tea.MouseMsg {
	m := tea.Mouse{X: x, Y: y}
	if button >= 0 && button < len(v1Buttons) {
		m.Button = v1Buttons[button]
	}
	if alt {
		m.Mod |= tea.ModAlt
	}
	if ctrl {
		m.Mod |= tea.ModCtrl
	}
	if shift {
		m.Mod |= tea.ModShift
	}
	switch action {
	case v1ActionRelease:
		return tea.MouseReleaseMsg(m)
	case v1ActionMotion:
		return tea.MouseMotionMsg(m)
	}
	switch m.Button {
	case tea.MouseWheelUp, tea.MouseWheelDown, tea.MouseWheelLeft, tea.MouseWheelRight:
		return tea.MouseWheelMsg(m)
	}
	return tea.MouseClickMsg(m)
}
