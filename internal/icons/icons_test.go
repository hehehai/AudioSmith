package icons

import (
	"bufio"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestGenerated checks that solar_gen.go holds every icon names.txt lists,
// so a name added without go generate fails here.
func TestGenerated(t *testing.T) {
	src, err := os.ReadFile("solar_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("names.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		name, _, _ := strings.Cut(sc.Text(), "#")
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		n++
		if !strings.Contains(string(src), "solar("+strconv.Quote(name)+",") {
			t.Errorf("%s is in names.txt but not generated: run go generate", name)
		}
	}
	if got := strings.Count(string(src), " = solar("); got != n {
		t.Errorf("solar_gen.go has %d icons, names.txt %d: run go generate", got, n)
	}
	if Soundwave.Linear() == nil || Soundwave.Bold() == nil || Soundwave.Get(true) != Soundwave.Bold() {
		t.Error("variants")
	}
}

// TestHugeicons checks that Play and Pause are the Hugeicons ones, not
// Solar's, in both variants.
func TestHugeicons(t *testing.T) {
	for _, ic := range []Icon{Play, Pause} {
		if !strings.HasPrefix(ic.Name, "hugeicons:") || ic.Linear() == nil || ic.Bold() == nil || ic.Linear() == ic.Bold() {
			t.Errorf("%q: want a Hugeicon with two variants", ic.Name)
		}
	}
	if Play.Name != "hugeicons:play" || Pause.Name != "hugeicons:pause" {
		t.Errorf("names %q %q", Play.Name, Pause.Name)
	}
}

// Parsing is lazy in the app. Exercise both SVGs for every generated icon
// here, even those used only in rarely visited settings panels.
func TestSolarArtwork(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "solar_gen.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if fn, ok := call.Fun.(*ast.Ident); !ok || fn.Name != "solar" {
			return true
		}
		for _, arg := range call.Args[1:] {
			body, err := strconv.Unquote(arg.(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			parse(body)
		}
		return false
	})
}

func TestLazyVariant(t *testing.T) {
	ic := solar("test", `<circle cx="6" cy="6" r="2"/>`, `<circle cx="6" cy="6" r="3"/>`)
	copy := ic
	if ic.linear.svg != nil || ic.bold.svg != nil {
		t.Fatal("parsed during initialization")
	}
	if copy.Get(false) != ic.Linear() || ic.linear.svg == nil || ic.bold.svg != nil {
		t.Fatal("wrong variant or duplicate parse")
	}
	if (Icon{}).Get(false) != nil || (Icon{}).Get(true) != nil {
		t.Fatal("empty icon is not empty")
	}
}
