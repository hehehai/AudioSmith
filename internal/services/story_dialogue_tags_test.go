package services

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp/dsptest"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	vd "github.com/hehehai/AudioSmith/internal/voicedesign"
)

func TestCleanSoulXLaughter(t *testing.T) {
	cases := []struct {
		name       string
		tagged     string
		say        string
		wantTagged string
		wantSay    string
	}{
		{
			name:       "leading haha stripped",
			tagged:     "哈哈，<|laughter|>这也太真实了",
			say:        "哈哈，这也太真实了",
			wantTagged: "<|laughter|>这也太真实了",
			wantSay:    "这也太真实了",
		},
		{
			name:       "mid-clause haha before tag keeps prior comma",
			tagged:     "别提了，哈哈，<|laughter|>上周我也这样。",
			say:        "别提了，哈哈，上周我也这样。",
			wantTagged: "别提了，<|laughter|>上周我也这样。",
			wantSay:    "别提了，上周我也这样。",
		},
		{
			name:       "trailing haha after tag stripped with comma",
			tagged:     "天哪，<|laughter|>哈哈，太真实了",
			say:        "天哪，哈哈，太真实了",
			wantTagged: "天哪，<|laughter|>太真实了",
			wantSay:    "天哪，太真实了",
		},
		{
			name:       "both sides laugh words stripped",
			tagged:     "别提了，嘿嘿，<|laughter|>哈哈哈，真的太逗了",
			say:        "别提了，嘿嘿，哈哈哈，真的太逗了",
			wantTagged: "别提了，<|laughter|>真的太逗了",
			wantSay:    "别提了，真的太逗了",
		},
		{
			name:       "english before and after",
			tagged:     "Wait, haha, <|laughter|> hehe, I had no idea!",
			say:        "Wait, haha, hehe, I had no idea!",
			wantTagged: "Wait, <|laughter|>I had no idea!",
			wantSay:    "Wait, I had no idea!",
		},
		{
			name:       "plain haha without tag untouched",
			tagged:     "哈哈，这确实挺有意思的。",
			say:        "哈哈，这确实挺有意思的。",
			wantTagged: "哈哈，这确实挺有意思的。",
			wantSay:    "哈哈，这确实挺有意思的。",
		},
		{
			name:       "single interjection hei untouched",
			tagged:     "<|laughter|>嘿，真有意思。",
			say:        "嘿，真有意思。",
			wantTagged: "<|laughter|>嘿，真有意思。",
			wantSay:    "嘿，真有意思。",
		},
		{
			name:       "word containing ha untouched",
			tagged:     "She lives in Omaha, <|laughter|>really!",
			say:        "She lives in Omaha, really!",
			wantTagged: "She lives in Omaha, <|laughter|>really!",
			wantSay:    "She lives in Omaha, really!",
		},
		{
			name:       "sentence-final bang preserved when text precedes",
			tagged:     "这也太离谱了<|laughter|>哈哈哈！",
			say:        "这也太离谱了哈哈哈！",
			wantTagged: "这也太离谱了<|laughter|>！",
			wantSay:    "这也太离谱了！",
		},
		{
			name:       "non-adjacent haha untouched",
			tagged:     "今天哈哈大笑了一场，<|laughter|>太开心了。",
			say:        "今天哈哈大笑了一场，太开心了。",
			wantTagged: "今天哈哈大笑了一场，<|laughter|>太开心了。",
			wantSay:    "今天哈哈大笑了一场，太开心了。",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotTagged, gotSay := cleanSoulXLaughter(tc.tagged, tc.say)
			if gotTagged != tc.wantTagged || gotSay != tc.wantSay {
				t.Errorf("cleanSoulXLaughter(%q, %q) = (%q, %q), want (%q, %q)",
					tc.tagged, tc.say, gotTagged, gotSay, tc.wantTagged, tc.wantSay)
			}
		})
	}
}

func TestInsertDialogueTag(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		tag    string
		want   string
		wantOK bool
	}{
		{"zh mid-clause laughter", "别提了，上周我也遇到过。", "<|laughter|>", "别提了，<|laughter|>上周我也遇到过。", true},
		{"zh exclamation lead-in", "天哪！这也太真实了吧。", "<|laughter|>", "天哪！<|laughter|>这也太真实了吧。", true},
		{"zh ellipsis lead-in", "等一下……你认真的吗？", "<|laughter|>", "等一下……<|laughter|>你认真的吗？", true},
		{"en mid-clause laughter", "Oh really, I had no idea!", "<|laughter|>", "Oh really, <|laughter|>I had no idea!", true},
		{"no short lead-in does not force turn start", "我今天去公园玩了特别开心！", "<|laughter|>", "我今天去公园玩了特别开心！", false},
		{"long lead-in skipped", "我觉得这件事还是应该先和大家好好商量一下，然后再决定。", "<|laughter|>", "我觉得这件事还是应该先和大家好好商量一下，然后再决定。", false},
		{"en long lead-in skipped", "I honestly think we should talk this through first, then decide.", "<|laughter|>", "I honestly think we should talk this through first, then decide.", false},
		{"written haha skips auto laughter", "哈哈，这也太真实了！", "<|laughter|>", "哈哈，这也太真实了！", false},
		{"written hehe skips auto laughter", "Hehe, that's hilarious!", "<|laughter|>", "Hehe, that's hilarious!", false},
		{"sigh at turn start", "今天真是太累了。", "<|sigh|>", "<|sigh|>今天真是太累了。", true},
		{"sigh after opening ai", "唉，今天真是太累了。", "<|sigh|>", "唉，<|sigh|>今天真是太累了。", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := insertDialogueTag(tc.text, tc.tag)
			if got != tc.want || ok != tc.wantOK {
				t.Errorf("insertDialogueTag(%q, %q) = (%q, %v), want (%q, %v)",
					tc.text, tc.tag, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestSoulXLaughterCooldownAndW0CleaningInPipeline(t *testing.T) {
	e := newLongformEnv(t, t.TempDir(), false)
	defer e.close()
	fd := &fakeDialogue{said: map[string]string{}}
	r := e.svc.Longform.render
	r.engine, r.recognizer = fd.executor, "m/asr"
	r.models = func(repo string) ModelInfo {
		if repo == "m/soulx" {
			return ModelInfo{Traits: TraitsFor("soulx_podcast", []string{"dialogue", "nonVerbal"}), Revision: "rs"}
		}
		return kokoroInfo(repo)
	}
	refA := filepath.Join(e.dir, "a.wav")
	refB := filepath.Join(e.dir, "b.wav")
	wav.WriteFile(refA, dsptest.Sine(24000, 1, 220, -14, 5, 0), wav.Float32, wav.Options{})
	wav.WriteFile(refB, dsptest.Sine(24000, 1, 300, -14, 5, 0), wav.Float32, wav.Options{})
	prod := DefaultStoryProduction()
	prod.Dialogue, prod.DialogueModel, prod.DialogueTags = true, "m/soulx", true
	spec := LongformSpec{
		Kind: core.ProjectStory, Title: "播客冷却测试", Model: "m/kokoro", Lang: "zh", Seed: 7,
		Voices: map[string]core.Take{
			"a": {RefAudio: refA, RefText: "你好，欢迎收听。"},
			"b": {RefAudio: refB, RefText: "今天聊点轻松的。"},
		},
		Chapters: []ChapterSpec{{Lines: []LineSpec{
			// T0 (A): explicit [laughter] next to 哈哈 → W0 cleaned, starts cooldown for A at 0.
			{ID: "0", Character: "A", Emotion: EmotionHappy, Intensity: 2, Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "哈哈，[laughter] 这也太真实了！"}}},
			// T1 (B): auto-laughter eligible (W2 mid-clause), B has not laughed yet.
			{ID: "1", Character: "B", Emotion: EmotionHappy, Intensity: 2, Spans: []SpanSpec{{Voice: "b", Character: "B", Text: "说真的，每次我都这样。"}}},
			// T2 (A): distance 2 < 3 → auto-laughter skipped by cooldown!
			{ID: "2", Character: "A", Emotion: EmotionExcited, Intensity: 3, Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "别提了，上周我也撞见了。"}}},
			// T3 (A): distance 3 >= 3 → cooldown expired, W2 auto-laughter allowed again!
			{ID: "3", Character: "A", Emotion: EmotionHappy, Intensity: 2, Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "天哪，结果居然真的成了！"}}},
			// T4 (A): distance 1 < 3, but explicit hand-written [laughter] is always respected!
			{ID: "4", Character: "A", Emotion: EmotionSteady, Intensity: 0, Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "对了，[laughter] 哈哈，还有后续呢。"}}},
			// T5 (B): distance 4 >= 3, but no short lead-in clause → never forced at turn start!
			{ID: "5", Character: "B", Emotion: EmotionHappy, Intensity: 2, Spans: []SpanSpec{{Voice: "b", Character: "B", Text: "我早就猜到会是这个结局了！"}}},
		}}},
		Production: prod, Audition: true,
	}
	rr, err := e.svc.Longform.Start(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	_, body := e.wait(t, rr.ID)
	if body.Chapters[0].State != "done" {
		t.Fatalf("chapter state = %+v", body.Chapters[0])
	}
	if len(fd.calls) != 1 {
		t.Fatalf("expected 1 dialogue call (ASR say aligned after W0 clean), got %d", len(fd.calls))
	}
	got := make([]string, len(fd.calls[0].Turns))
	for i, turn := range fd.calls[0].Turns {
		got[i] = turn.Text
	}
	want := []string{
		"<|laughter|>这也太真实了！",
		"说真的，<|laughter|>每次我都这样。",
		"别提了，上周我也撞见了。",
		"天哪，<|laughter|>结果居然真的成了！",
		"对了，<|laughter|>还有后续呢。",
		"我早就猜到会是这个结局了！",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("turns:\n got %q\nwant %q", got, want)
	}
}

func TestSoulXPodcastDynamicReferenceDelivery(t *testing.T) {
	e := newLongformEnv(t, t.TempDir(), false)
	defer e.close()
	fd := &fakeDialogue{said: map[string]string{}}
	r := e.svc.Longform.render
	r.engine, r.recognizer = fd.executor, "m/asr"
	r.models = func(repo string) ModelInfo {
		switch repo {
		case "m/soulx":
			return ModelInfo{Traits: TraitsFor("soulx_podcast", []string{"dialogue", "nonVerbal"}), Revision: "rs"}
		case "m/cv":
			return ModelInfo{Traits: TraitsFor("qwen3_tts", []string{"sampling", "voiceStyle", "instruct", "language"}), Revision: "rc"}
		}
		return kokoroInfo(repo)
	}
	prod := DefaultStoryProduction()
	prod.Dialogue, prod.DialogueModel = true, "m/soulx"
	spec := LongformSpec{
		Kind: core.ProjectStory, Title: "动态参考音", Model: "m/cv", Lang: "zh", Seed: 7, Scene: "深夜暴雨",
		Voices: map[string]core.Take{
			"a": {Voice: "Vivian"},
			"b": {Voice: "Dylan"},
		},
		Chapters: []ChapterSpec{{Lines: []LineSpec{
			{ID: "1", Character: "A", Emotion: EmotionSad, Intensity: 3, Persona: "忧郁诗人", Direction: "低沉哽咽", Speed: 0.8,
				Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "你听说那家店了吗？"}}},
			{ID: "2", Character: "B", Emotion: EmotionSteady,
				Spans: []SpanSpec{{Voice: "b", Character: "B", Text: "听说了，周末一起去看看。"}}},
		}}},
		Production: prod, Audition: true,
	}
	rr, err := e.svc.Longform.Start(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	_, body := e.wait(t, rr.ID)
	if body.Chapters[0].State != "done" {
		t.Fatalf("chapter %+v", body.Chapters[0])
	}
	e.synth.mu.Lock()
	calls := slices.Clone(e.synth.calls)
	e.synth.mu.Unlock()
	if len(calls) != 2 {
		t.Fatalf("expected 2 reference synth calls, got %d: %+v", len(calls), calls)
	}
	wantLine := vd.PodcastRefLine("zh")
	wantStyle := vd.PodcastRefStyle("zh")
	for idx, spName := range []string{"Vivian", "Dylan"} {
		c := calls[idx]
		if c.Text != wantLine {
			t.Errorf("ref[%d] text = %q, want %q", idx, c.Text, wantLine)
		}
		if c.Voice != spName+", "+wantStyle {
			t.Errorf("ref[%d] voice = %q, want %q", idx, c.Voice, spName+", "+wantStyle)
		}
		if strings.Contains(c.Voice, "暴雨") || strings.Contains(c.Voice, "哽咽") || strings.Contains(c.Voice, "忧郁") {
			t.Errorf("ref[%d] leaked line scene/persona/direction: %q", idx, c.Voice)
		}
		if c.Speed != nil && *c.Speed != 1 {
			t.Errorf("ref[%d] leaked speed: %v", idx, *c.Speed)
		}
	}
	if len(fd.calls) != 1 || fd.calls[0].Speakers[0].RefText != wantLine {
		t.Errorf("dialogue speaker ref text = %+v", fd.calls)
	}
}

func TestNonSoulXAndBookKeepPortableRef(t *testing.T) {
	e := newLongformEnv(t, t.TempDir(), false)
	defer e.close()
	r := e.svc.Longform.render
	r.engine, r.recognizer = (&fakeDialogue{said: map[string]string{}}).executor, "m/asr"
	r.models = func(repo string) ModelInfo {
		switch repo {
		case "m/soulx":
			return ModelInfo{Traits: TraitsFor("soulx_podcast", []string{"dialogue", "nonVerbal"}), Revision: "rs"}
		case "m/moss":
			return ModelInfo{Traits: TraitsFor(FamilyMossTTSD, []string{"dialogue"}), Revision: "rm"}
		case "m/cv":
			return ModelInfo{Traits: TraitsFor("qwen3_tts", []string{"sampling", "voiceStyle", "instruct", "language"}), Revision: "rc"}
		}
		return kokoroInfo(repo)
	}
	wantPlain := PortableLine("zh")
	// 1) Audiobook with SoulX-Podcast dialogue block keeps PortableLine without podcast style.
	prod := DefaultStoryProduction()
	prod.Dialogue, prod.DialogueModel = true, "m/soulx"
	book := ChapterParams{
		Render: "r", Index: 0, Model: "m/cv", Lang: "zh", Seed: 7, Output: "/tmp/b.wav", Workflow: string(core.ProjectAudiobook),
		Production: prod,
		Voices:     map[string]core.Take{"a": {Voice: "Vivian"}, "b": {Voice: "Dylan"}},
		Lines: []LineSpec{
			{ID: "1", Character: "A", Block: 1, Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "你好。"}}},
			{ID: "2", Character: "B", Block: 1, Spans: []SpanSpec{{Voice: "b", Character: "B", Text: "你好呀。"}}},
		},
	}
	steps, _, _, err := chapterRenderer{r}.program(ctx, &book, r.model(book.Model), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range steps {
		if s.dialogue != nil {
			if got := s.dialogue.seg.job.refs[0].text; got != wantPlain {
				t.Errorf("audiobook SoulX ref text = %q, want PortableLine %q", got, wantPlain)
			}
			break
		}
	}
	// 2) Story with MOSS-TTSD keeps PortableLine.
	prod.DialogueModel = "m/moss"
	mossStory := ChapterParams{
		Render: "r", Index: 0, Model: "m/cv", Lang: "zh", Seed: 7, Output: "/tmp/m.wav", Workflow: string(core.ProjectStory),
		Production: prod,
		Voices:     map[string]core.Take{"a": {Voice: "Vivian"}, "b": {Voice: "Dylan"}},
		Lines: []LineSpec{
			{ID: "1", Character: "A", Spans: []SpanSpec{{Voice: "a", Character: "A", Text: "你好。"}}},
			{ID: "2", Character: "B", Spans: []SpanSpec{{Voice: "b", Character: "B", Text: "你好呀。"}}},
		},
	}
	steps, _, _, err = chapterRenderer{r}.program(ctx, &mossStory, r.model(mossStory.Model), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range steps {
		if s.dialogue != nil {
			if got := s.dialogue.seg.job.refs[0].text; got != wantPlain {
				t.Errorf("MOSS story ref text = %q, want PortableLine %q", got, wantPlain)
			}
			break
		}
	}
}
