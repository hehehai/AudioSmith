package settings

import "testing"

func TestMusicStyleLibrary(t *testing.T) {
	docs := &memDocs{}
	st, err := Open(t.Context(), docs, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := MusicRecipe{ID: "custom", Name: "夜", Prompt: "Bossa nova", Instrumental: true, Duration: 45, BPM: "92", Key: "Am", TimeSignature: "4/4"}
	if err := st.Update(t.Context(), func(s *Settings) {
		s.Music.Recipes = []MusicRecipe{want}
		s.Music.StyleStars = []string{"lofi"}
	}); err != nil {
		t.Fatal(err)
	}
	again, err := Open(t.Context(), docs, nil)
	if err != nil {
		t.Fatal(err)
	}
	copy := again.Get().Music
	copy.StyleStars[0] = ""
	copy.Recipes[0].Prompt = ""
	if got := again.Get().Music; got.Recipes[0] != want || got.StyleStars[0] != "lofi" {
		t.Fatalf("recipe not isolated: %+v", got)
	}
}
