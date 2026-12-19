package settings

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestM2Defaults(t *testing.T) {
	d := Defaults()
	if !d.Dictation.Enabled || d.Dictation.Shortcut != DefaultShortcut || d.Dictation.Mode != DictationToggle ||
		d.Dictation.Output != OutputPaste || !d.Dictation.Cleanup || !d.Dictation.Sounds || d.Transcribe.Mode != TranscribeAccurate ||
		d.Transcribe.OutputFormat != TranscribeOutputTXT {
		t.Fatalf("defaults %+v %+v", d.Dictation, d.Transcribe)
	}
	// A document from before M2 gains them.
	s, _, err := migrate([]byte(`{"version":1,"general":{"language":"en"}}`))
	if err != nil || s.Dictation != d.Dictation || s.Transcribe != d.Transcribe {
		t.Fatalf("old document: %+v %v", s.Dictation, err)
	}
	// Legacy transcribe without outputFormat defaults to txt.
	s, _, err = migrate([]byte(`{"version":2,"transcribe":{"mode":"fast"}}`))
	if err != nil || s.Transcribe.Mode != TranscribeFast || s.Transcribe.OutputFormat != TranscribeOutputTXT {
		t.Fatalf("legacy transcribe: %+v %v", s.Transcribe, err)
	}
	// Invalid outputFormat in stored JSON falls back to txt.
	s, _, err = migrate([]byte(`{"version":2,"transcribe":{"outputFormat":"docx"}}`))
	if err != nil || s.Transcribe.OutputFormat != TranscribeOutputTXT {
		t.Fatalf("invalid outputFormat: %+v %v", s.Transcribe, err)
	}
	// A partial section keeps what it has.
	s, _, _ = migrate([]byte(`{"dictation":{"mode":"hold"}}`))
	if s.Dictation.Mode != DictationHold || s.Dictation.Shortcut != DefaultShortcut || !s.Dictation.Enabled {
		t.Fatalf("partial: %+v", s.Dictation)
	}
}

func TestM2Normalize(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	long := strings.Repeat("词", MaxVocabulary+20)
	err := s.Update(ctx, func(s *Settings) {
		s.Dictation.Mode = "sometimes"
		s.Dictation.Output = "fax"
		s.Dictation.Vocabulary = "  " + long
		s.Dictation.Shortcut = " Alt+D "
		s.Transcribe.Mode = "slow"
		s.Transcribe.OutputFormat = "bogus"
		s.LLM.Providers = []LLMProvider{{ID: "ollama", Headers: map[string]string{"a": "b"}}}
		s.LLM.Skills = map[string][]LLMRoute{"dictation_cleanup": {{Provider: "ollama"}}}
	})
	if err != nil {
		t.Fatal(err)
	}
	g := s.Get()
	if g.Dictation.Mode != DictationToggle || g.Dictation.Output != OutputPaste || g.Dictation.Shortcut != "Alt+D" ||
		utf8.RuneCountInString(g.Dictation.Vocabulary) != MaxVocabulary || g.Transcribe.Mode != TranscribeAccurate ||
		g.Transcribe.OutputFormat != TranscribeOutputTXT {
		t.Fatalf("normalized %+v %+v", g.Dictation, g.Transcribe)
	}
	for _, valid := range []string{TranscribeOutputTXT, TranscribeOutputMD, TranscribeOutputMDPlain, TranscribeOutputSRT, TranscribeOutputVTT, TranscribeOutputASS} {
		if err := s.Update(ctx, func(s *Settings) { s.Transcribe.OutputFormat = " " + strings.ToUpper(valid) + " " }); err != nil {
			t.Fatal(err)
		}
		if got := s.Get().Transcribe.OutputFormat; got != valid {
			t.Fatalf("outputFormat %q -> %q, want %q", valid, got, valid)
		}
	}
	// Get returns deep copies.
	g.LLM.Providers[0].Headers["a"] = "x"
	g.LLM.Skills["dictation_cleanup"][0].Provider = "x"
	again := s.Get()
	if again.LLM.Providers[0].Headers["a"] != "b" || again.LLM.Skills["dictation_cleanup"][0].Provider != "ollama" {
		t.Fatal("Get shares LLM state")
	}
}
