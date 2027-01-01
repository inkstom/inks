package ui

import (
	"errors"
	"image"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// TestVaultStepsOffscreen runs the vault selftest steps against an App
// drawn off-screen, frame by frame: everything but real input and dialogs.
func TestVaultStepsOffscreen(t *testing.T) {
	t.Setenv("INKS_USER_DATA", t.TempDir())
	dir := t.TempDir()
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
	for i, step := range vaultSteps(dir) {
		for tries := 0; ; tries++ {
			frame()
			err := step(a)
			if errors.Is(err, errWait) && tries < 400 {
				time.Sleep(5 * time.Millisecond)
				continue
			}
			if err != nil {
				t.Fatalf("step %d: %v", i+1, err)
			}
			break
		}
	}
	frame()
}
