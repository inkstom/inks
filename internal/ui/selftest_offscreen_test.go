package ui

import (
	"errors"
	"image"
	"os"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// TestSelfTestOffscreen runs the whole make selftest script against an App
// drawn off-screen, for Macs where no window can draw (the lock screen,
// SSH). Steps that need the native menu or a real window fail here; make
// selftest stays the real check.
func TestSelfTestOffscreen(t *testing.T) {
	if os.Getenv("INKS_SELFTEST_OFFSCREEN") == "" {
		t.Skip("set INKS_SELFTEST_OFFSCREEN=1")
	}
	t.Setenv("INKS_USER_DATA", t.TempDir())
	a := newApp(NewShared(), new(app.Window))
	a.windows = append(a.windows, a)
	var r input.Router
	frame := func() {
		gtx := layout.Context{Ops: new(op.Ops), Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: time.Now(), Constraints: layout.Exact(image.Pt(1200, 800))}
		a.gtx, a.inFrame = gtx, true
		a.runTasks()
		a.drawUI(gtx)
		a.inFrame = false
		r.Frame(gtx.Ops)
	}
	steps := SelfTest(t.TempDir()).steps
	passed := 0
	for i, step := range steps {
		for tries := 0; ; tries++ {
			frame()
			err := step(a)
			if errors.Is(err, errWait) && tries < 400 {
				time.Sleep(25 * time.Millisecond) // up to 10s, as background work (highlighting, plugins, git) finishes
				continue
			}
			if err != nil {
				t.Errorf("step %d: %v (status %q)", i+1, err, a.status)
			} else {
				passed++
			}
			break
		}
		frame()
		time.Sleep(33 * time.Millisecond) // two display frames, as the real runner waits between steps
	}
	t.Logf("%d of %d checks passed", passed, len(steps))
}
