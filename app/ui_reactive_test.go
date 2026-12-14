package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// A page rebuilds with a fresh temporary switch and a field also bound
// outside the page. Leaving it must drop only the page's bindings.
func TestPointerBindingLifetime(t *testing.T) {
	a := new(app)
	a.initUI()
	var shared bool
	visible := ui.NewSignal(true)
	var fixed *ui.Signal[bool]
	tt := ui.NewTester(func() {
		fixed = usePtr(a, &shared)
		ui.Switch(fixed, "Always")
		ui.Dynamic(func() {
			_ = a.rev.Get()
			if !visible.Get() {
				return
			}
			var temp bool
			ui.Switch(usePtr(a, &temp), "Temporary")
			ui.Switch(usePtr(a, &shared), "Shared")
		})
	}, 320, 240)
	defer tt.Close()
	settle(tt)
	for range 30 {
		a.bump()
		tt.Frame()
	}
	if n := len(a.ptrs); n != 2 {
		t.Errorf("after rebuilds: %d bindings, want 2", n)
	}
	if err := tt.Click("Shared"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !shared || !fixed.Peek() {
		t.Fatal("widget edit did not reach the model and the other switch")
	}
	visible.Set(false)
	settle(tt)
	if n := len(a.ptrs); n != 1 {
		t.Errorf("after hiding: %d bindings, want 1", n)
	}
	shared = false
	a.bump()
	settle(tt)
	if fixed.Peek() {
		t.Fatal("the surviving binding stopped following the model")
	}
}
