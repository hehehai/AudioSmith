package services

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/store/sqlitestore"
)

func BenchmarkMusicList(b *testing.B) {
	ctx := context.Background()
	st, err := sqlitestore.Open(ctx, b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()

	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	txt := strings.Repeat("AudioSmith benchmark script line with enough text to represent real takes. ", 12)
	for i := range 2000 {
		tk := core.Take{
			ID:        fmt.Sprintf("t%05d", i),
			CreatedAt: t0.Add(time.Duration(i) * time.Second),
			File:      fmt.Sprintf("t%05d.wav", i),
			Text:      txt,
			Model:     "mlx-community/Qwen3-TTS",
			Origin:    core.TakeStudio,
		}
		if i%100 == 0 {
			tk.Origin = core.TakeMusic
			tk.Model = "Serveurperso/ACE-Step-1.5-GGUF"
			tk.Music = &core.TakeMusicMeta{ModelID: "ace-step-1.5-turbo-gguf", Prompt: "Acoustic guitar"}
		}
		if err := st.Takes().Put(ctx, tk); err != nil {
			b.Fatal(err)
		}
	}

	svc := New(Config{Store: st, Bus: core.NewBus()})
	defer svc.Close(ctx)

	b.ReportAllocs()
	for b.Loop() {
		got, err := svc.Music.List(ctx, 20)
		if err != nil || len(got) != 20 {
			b.Fatalf("Music.List = %d, %v", len(got), err)
		}
	}
}
