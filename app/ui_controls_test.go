package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
)

func pixelAt(img *image.RGBA, x, y int) color.RGBA {
	b := img.Bounds()
	if x < b.Min.X {
		x = b.Min.X
	}
	if x >= b.Max.X {
		x = b.Max.X - 1
	}
	if y < b.Min.Y {
		y = b.Min.Y
	}
	if y >= b.Max.Y {
		y = b.Max.Y - 1
	}
	return img.RGBAAt(x, y)
}

func colorDiff(a, b color.RGBA) int {
	abs := func(v int) int {
		if v < 0 {
			return -v
		}
		return v
	}
	return abs(int(a.R)-int(b.R)) + abs(int(a.G)-int(b.G)) + abs(int(a.B)-int(b.B))
}

// assertRoundedControl verifies on the rendered RGBA image that the control at
// rect r has a ~10px (radiusControl) corner rather than MyGo's hardcoded 6px:
//   - For R=6, the arc vertex sits at 6*(1-1/sqrt(2)) ≈ 1.76px, so (2,2) is
//     already inside the control's border/fill.
//   - For R=10, the arc vertex sits at 10*(1-1/sqrt(2)) ≈ 2.93px, so (2,2)
//     remains outside (matching the surrounding background), while the top
//     straight edge at (r.X+12, r.Y) is visibly painted.
func assertRoundedControl(t *testing.T, img *image.RGBA, name string, r ui.Rect) {
	t.Helper()
	if r.W < 24 || r.H < 20 {
		t.Fatalf("%s: unexpected bounds %+v", name, r)
	}
	x0, y0 := int(r.X+0.5), int(r.Y+0.5)
	bg := pixelAt(img, x0, y0)
	// Corner diagonal at (2, 2): outside a 10px rounded rect, inside a 6px one.
	corner := pixelAt(img, x0+2, y0+2)
	if d := colorDiff(corner, bg); d > 12 {
		t.Errorf("%s at %+v: pixel (2,2)=%v differs from corner bg=%v (diff=%d); expected radiusControl (10px), looks like hardcoded 6px",
			name, r, corner, bg, d)
	}
	// Top straight edge well past the 10px corner must be visibly painted
	// (either border or fill), proving we sampled the actual control.
	edgePainted := false
	for dy := 0; dy <= 3; dy++ {
		if colorDiff(pixelAt(img, x0+14, y0+dy), bg) > 12 {
			edgePainted = true
			break
		}
	}
	if !edgePainted {
		t.Errorf("%s at %+v: top edge (14,0..3) matches bg=%v; control border/fill not visible at bounds", name, r, bg)
	}
}

func TestControlWrappersCornerRadius(t *testing.T) {
	th := ui.LightTheme()
	styleTheme(th)

	textSig := ui.NewSignal("")
	areaSig := ui.NewSignal("")
	selSig := ui.NewSignal("One")
	cbSig := ui.NewSignal("Alpha")
	acSig := ui.NewSignal("")
	togSig := ui.NewSignal(false)
	flatSig := ui.NewSignal("")

	tt := ui.NewTester(func() {
		ui.ThemeScope(th, func() {
			ui.Column().Style(s.Padding(20), s.Gap(12), s.Background(s.Palette.Background)).Children(func() {
				uiButton("WrappedBtn").Label("WrappedBtn")
				uiPrimaryButton("WrappedPrimary").Label("WrappedPrimary")
				uiTextInput(textSig).Label("WrappedInput").Style(s.Width(180))
				uiTextArea(areaSig).Label("WrappedArea").Style(s.Width(180), s.Height(60))
				uiSelect(selSig, []string{"One", "Two"}).Label("WrappedSelect").Style(s.Width(140))
				uiCombobox(cbSig, []string{"Alpha", "Beta"}).Label("WrappedCombo").Style(s.Width(160))
				uiAutocomplete(acSig, []string{"En", "Zh"}).Label("WrappedAuto").Style(s.Width(160))
				uiMenuButton("WrappedMenu", func(m *ui.Menu) { m.Item("A").OnClick(func() {}) }).Label("WrappedMenu")
				uiToggle(togSig, "WrappedToggle").Label("WrappedToggle")
				uiTextInput(flatSig).Label("FlatInput").Style(s.Width(180), s.Radius(0), s.Background(s.Hex("#336699")))
				// Negative control: bare ui.Button still has MyGo's hardcoded 6px radius.
				ui.Button("RawBtn").Label("RawBtn").Style(s.Background(s.Hex("#336699")))
			})
		})
	}, 420, 720)
	t.Cleanup(tt.Close)
	tt.Frame()

	img := tt.Image()
	for _, name := range []string{
		"WrappedBtn", "WrappedPrimary", "WrappedInput", "WrappedArea",
		"WrappedSelect", "WrappedCombo", "WrappedAuto", "WrappedMenu", "WrappedToggle",
	} {
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("control %q not found", name)
		}
		assertRoundedControl(t, img, name, r)
	}

	// Verify explicit caller .Style(s.Radius(0)) override still works.
	flatRect, ok := tt.Find("FlatInput")
	if !ok {
		t.Fatal("FlatInput not found")
	}
	fx, fy := int(flatRect.X+0.5), int(flatRect.Y+0.5)
	pageBg := pixelAt(img, 2, 2)
	if colorDiff(pixelAt(img, fx+1, fy+1), pageBg) <= 12 {
		t.Errorf("FlatInput with explicit Radius(0) did not paint corner (1,1): got %v, pageBg %v",
			pixelAt(img, fx+1, fy+1), pageBg)
	}

	// Sanity check our detector: bare ui.Button (6px) paints pixel (2,2).
	rawRect, ok := tt.Find("RawBtn")
	if !ok {
		t.Fatal("RawBtn not found")
	}
	rx, ry := int(rawRect.X+0.5), int(rawRect.Y+0.5)
	if colorDiff(pixelAt(img, rx+2, ry+2), pageBg) <= 12 {
		t.Errorf("sanity check failed: RawBtn (6px) should paint (2,2), got %v vs pageBg %v",
			pixelAt(img, rx+2, ry+2), pageBg)
	}
}

func TestDictationPageControlsUseRadiusControl(t *testing.T) {
	prev := i18n.Locale()
	t.Cleanup(func() { i18n.SetLocale(prev) })
	i18n.SetLocale("en")

	a, tt := newMusicTestApp(t, &fakeMusicRunner{})
	a.navigate("/dictation")
	tt.Frame()

	img := tt.Image()
	area, ok := tt.AccessByRole(ui.RoleTextField, i18n.T("Try it"))
	if !ok {
		t.Fatalf("/dictation TextArea %q not found", i18n.T("Try it"))
	}
	assertRoundedControl(t, img, "/dictation:TextArea", area.Bounds)

	btn, ok := tt.AccessByRole(ui.RoleButton, i18n.T("Start dictation"))
	if !ok {
		t.Fatalf("/dictation Button %q not found", i18n.T("Start dictation"))
	}
	assertRoundedControl(t, img, "/dictation:Start dictation", btn.Bounds)
}

func TestCommonPagesControlsUseRadiusControl(t *testing.T) {
	prev := i18n.Locale()
	t.Cleanup(func() { i18n.SetLocale(prev) })
	i18n.SetLocale("en")

	a, tt := newMusicTestApp(t, &fakeMusicRunner{})

	// Settings → Dictation has Select controls (model/language/device) and TextArea (vocabulary).
	a.navigate("/settings/dictation")
	tt.Frame()
	img := tt.Image()
	var checkedSelect, checkedArea bool
	for _, acc := range tt.AccessAll() {
		if acc.Bounds.W < 24 || acc.Bounds.H < 20 {
			continue
		}
		if acc.Role == ui.RolePopUpButton && !checkedSelect {
			assertRoundedControl(t, img, "/settings/dictation:Select("+acc.Name+")", acc.Bounds)
			checkedSelect = true
		}
		if acc.Role == ui.RoleTextField && acc.Multiline && !checkedArea {
			assertRoundedControl(t, img, "/settings/dictation:TextArea("+acc.Name+")", acc.Bounds)
			checkedArea = true
		}
	}
	if !checkedSelect {
		t.Fatalf("/settings/dictation: no visible Select (RolePopUpButton) found")
	}

	// Studio has a primary Button and TextArea.
	a.navigate("/studio")
	tt.Frame()
	img = tt.Image()
	if gen, ok := tt.AccessByRole(ui.RoleButton, i18n.T("Generate")); ok {
		assertRoundedControl(t, img, "/studio:Generate", gen.Bounds)
	} else {
		t.Fatalf("/studio: Generate button not found")
	}

	// Settings → Local API has a TextInput (Port) and Button.
	a.navigate("/settings/api")
	tt.Frame()
	img = tt.Image()
	var checkedInput bool
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleTextField && !acc.Multiline && acc.Bounds.W >= 24 && acc.Bounds.H >= 20 {
			assertRoundedControl(t, img, "/settings/api:TextInput("+acc.Name+")", acc.Bounds)
			checkedInput = true
			break
		}
	}
	if !checkedInput {
		t.Fatalf("/settings/api: no visible single-line TextInput found")
	}
}

func TestNoBareMyGoControlsInApp(t *testing.T) {
	forbidden := map[string]bool{
		"Button":        true,
		"PrimaryButton": true,
		"TextInput":     true,
		"TextArea":      true,
		"Select":        true,
		"Combobox":      true,
		"Autocomplete":  true,
		"MenuButton":    true,
		"Toggle":        true,
		"Collapsible":   true,
	}

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read app dir: %v", err)
	}
	fset := token.NewFileSet()
	var violations []string
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == "ui_controls.go" {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || id.Name != "ui" {
				return true
			}
			if forbidden[sel.Sel.Name] {
				pos := fset.Position(call.Pos())
				violations = append(violations, filepath.Base(pos.Filename)+":"+strings.TrimPrefix(pos.String(), pos.Filename+":")+" calls ui."+sel.Sel.Name)
			}
			return true
		})
	}
	if len(violations) > 0 {
		t.Fatalf("bare MyGo control calls found (use ui_controls.go wrappers or collapsible instead):\n%s", strings.Join(violations, "\n"))
	}
}
