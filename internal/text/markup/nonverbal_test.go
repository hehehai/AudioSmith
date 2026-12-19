package markup

import (
	"slices"
	"testing"
)

func TestCanonicalNonVerbal(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		// English
		{"laughter", "laughter", true},
		{"  Laugh  ", "laughter", true},
		{"LAUGHS", "laughter", true},
		{"laughing", "laughter", true},
		{"giggle", "laughter", true},
		{"chuckle", "chuckle", true},
		{"Chuckling", "chuckle", true},
		{"chuckles", "chuckle", true},
		{"sigh", "sigh", true},
		{"sighs", "sigh", true},
		{"sighing", "sigh", true},
		{"breath", "breath", true},
		{"breathing", "breath", true},
		{"inhale", "breath", true},
		{"exhale", "breath", true},
		{"gasp", "breath", true},
		{"cough", "cough", true},
		{"coughing", "cough", true},
		{"coughs", "cough", true},
		{"throat_clearing", "throat_clearing", true},
		{"clear_throat", "throat_clearing", true},
		{"Clear  Throat", "throat_clearing", true},
		{"ahem", "throat_clearing", true},
		// Chinese
		{"笑", "laughter", true},
		{"大笑", "laughter", true},
		{"笑声", "laughter", true},
		{"哈哈", "laughter", true},
		{"轻笑", "chuckle", true},
		{"偷笑", "chuckle", true},
		{"干笑", "chuckle", true},
		{"苦笑", "chuckle", true},
		{"叹气", "sigh", true},
		{"叹息", "sigh", true},
		{"长叹", "sigh", true},
		{"呼吸", "breath", true},
		{"吸气", "breath", true},
		{"呼气", "breath", true},
		{"喘气", "breath", true},
		{"深呼吸", "breath", true},
		{"咳嗽", "cough", true},
		{"咳", "cough", true},
		{"轻咳", "cough", true},
		{"清嗓", "throat_clearing", true},
		{"清嗓子", "throat_clearing", true},
		{"咳一声", "throat_clearing", true},
		// Japanese
		{"笑い", "laughter", true},
		{"笑う", "laughter", true},
		{"くすくす", "chuckle", true},
		{"苦笑い", "chuckle", true},
		{"ため息", "sigh", true},
		{"溜息", "sigh", true},
		{"息", "breath", true},
		{"息を吸う", "breath", true},
		{"咳払い", "throat_clearing", true},
		// Spanish
		{"risa", "laughter", true},
		{"risas", "laughter", true},
		{"Reír", "laughter", true},
		{"risita", "chuckle", true},
		{"suspiro", "sigh", true},
		{"suspirar", "sigh", true},
		{"Respiración", "breath", true},
		{"respirar", "breath", true},
		{"jadeo", "breath", true},
		{"tos", "cough", true},
		{"toser", "cough", true},
		{"carraspeo", "throat_clearing", true},
		{"aclarar la garganta", "throat_clearing", true},
		// Non-matching
		{"", "", false},
		{"对话", "", false},
		{"dialogue", "", false},
		{"系统提示", "", false},
		{"Mara", "", false},
	}
	for _, tc := range cases {
		got, ok := CanonicalNonVerbal(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("CanonicalNonVerbal(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestMultilingualNonVerbalParseAndDowngrade(t *testing.T) {
	// Default vocabulary normalises zh/ja/es aliases and full-width 【…】
	// while keeping 【对话】 as Dialogue and 【系统提示】 as plain text.
	src := "【对话】\n甲：他[轻笑]着说【叹气】算了，[ため息] [suspiro] [清嗓子] 【系统提示】。\n【/对话】"
	d := Parse(src, nil)
	if len(d.Diags) != 0 {
		t.Fatalf("unexpected diags: %+v", d.Diags)
	}
	var kinds []string
	for _, tk := range d.Tokens {
		switch tk.Kind {
		case Dialogue:
			kinds = append(kinds, "dlg:"+tk.Name)
		case NonVerbal:
			kinds = append(kinds, "nv:"+tk.Name)
		case Text:
			if tk.Text == "【系统提示】。\n" || tk.Text == " 【系统提示】。\n" {
				kinds = append(kinds, "plain-fw")
			}
		}
	}
	want := []string{"dlg:open", "nv:chuckle", "nv:sigh", "nv:sigh", "nv:sigh", "nv:throat_clearing", "plain-fw", "dlg:close"}
	if !slices.Equal(kinds, want) {
		t.Errorf("tokens = %v, want %v (all=%v)", kinds, want, render(d.Tokens))
	}

	// OmniVoice-style allow-list (laughter + sigh, no chuckle/cough):
	// [轻笑] and 【くすくす】 downgrade chuckle → laughter; [咳嗽] becomes Unknown.
	omni := Parse("A[轻笑]B【くすくす】C[咳嗽]D", &Options{NonVerbal: []string{"laughter", "sigh"}})
	got := render(omni.Tokens)
	wantOmni := []string{`text "A"`, "nv laughter", `text "B"`, "nv laughter", `text "C"`, "unknown [咳嗽]", `text "D"`}
	if !slices.Equal(got, wantOmni) {
		t.Errorf("omni parse:\n got  %q\n want %q", got, wantOmni)
	}
	if gc := codes(omni.Diags); !slices.Equal(gc, []string{CodeUnknownTag}) {
		t.Errorf("omni diags = %v", gc)
	}

	// ResolveNonVerbal direct checks.
	if got, ok := ResolveNonVerbal("轻笑", []string{"[laughter]", "[sigh]"}); !ok || got != "laughter" {
		t.Errorf("downgrade chuckle→laughter: (%q, %v)", got, ok)
	}
	if got, ok := ResolveNonVerbal("轻笑", []string{"laughter", "chuckle"}); !ok || got != "chuckle" {
		t.Errorf("exact chuckle: (%q, %v)", got, ok)
	}
	if got, ok := ResolveNonVerbal("咳嗽", []string{"laughter", "sigh"}); ok || got != "" {
		t.Errorf("unsupported cough should reject: (%q, %v)", got, ok)
	}
	if got, ok := ResolveNonVerbal("清嗓", nil); !ok || got != "throat_clearing" {
		t.Errorf("nil allow-list should accept canonical: (%q, %v)", got, ok)
	}
}
