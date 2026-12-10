package voicedesign

import "testing"

func TestSpanishLabels(t *testing.T) {
	for _, c := range Categories {
		info, _ := Info(c)
		if info.Label.Es == "" {
			t.Errorf("category %s lacks Es label", c)
		}
		for _, op := range info.Options {
			if op.Label.Es == "" {
				t.Errorf("option %s/%s lacks Es label", c, op.ID)
			}
		}
	}
	if op, ok := Lookup(Gender, "female"); !ok || op.Label.In("es-MX") != "Femenino" {
		t.Errorf("Lookup gender/female: %v", op.Label.In("es-MX"))
	}
	if got := (Text{En: "x", Zh: "y"}).In("es"); got != "x" {
		t.Errorf("missing Es should fall back to En, got %q", got)
	}
	if got := (Attributes{}).Summary("es"); got != "Automático — el modelo decide" {
		t.Errorf("Summary(es) = %q", got)
	}
}
