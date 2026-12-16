package services

import (
	"strings"
	"testing"

	"github.com/hehehai/AudioSmith/internal/core"
)

func TestExportMarkdownWithTimestamps(t *testing.T) {
	t.Run("with speakers and over one hour", func(t *testing.T) {
		tr := core.Transcript{
			Title: "Product Sync",
			Speakers: map[string]string{
				"S1": "张工",
				"S2": "李工",
			},
			Segments: []core.TranscriptSegment{
				{Start: 83.2, End: 88.0, Speaker: "S1", Text: "我们先看一下进度。"},
				{Start: 3665.9, End: 3670.0, Speaker: "S2", Text: "已经准备就绪。"},
			},
		}
		got, err := Export(tr, ExportMD)
		if err != nil {
			t.Fatalf("Export(md): %v", err)
		}
		want := "# Product Sync\n\n[00:01:23] 张工: 我们先看一下进度。\n\n[01:01:05] 李工: 已经准备就绪。\n"
		if string(got) != want {
			t.Fatalf("Export(md) =\n%q\nwant:\n%q", string(got), want)
		}
	})

	t.Run("without speakers or title", func(t *testing.T) {
		tr := core.Transcript{
			Segments: []core.TranscriptSegment{
				{Start: 5.0, End: 8.5, Text: "Hello world."},
				{Start: 62.0, End: 65.0, Text: "Second line."},
			},
		}
		got, err := Export(tr, ExportMD)
		if err != nil {
			t.Fatalf("Export(md): %v", err)
		}
		want := "[00:00:05] Hello world.\n\n[00:01:02] Second line.\n"
		if string(got) != want {
			t.Fatalf("Export(md) =\n%q\nwant:\n%q", string(got), want)
		}
	})
}

func TestExportMarkdownPlain(t *testing.T) {
	t.Run("with speaker turns", func(t *testing.T) {
		tr := core.Transcript{
			Title: "Weekly Standup",
			Speakers: map[string]string{
				"S1": "张工",
				"S2": "王工",
			},
			Segments: []core.TranscriptSegment{
				{Start: 0, End: 2, Speaker: "S1", Text: "早安，"},
				{Start: 2, End: 4, Speaker: "S1", Text: "今天同步两件事。"},
				{Start: 5, End: 8, Speaker: "S2", Text: "好的，请说。"},
			},
		}
		got, err := Export(tr, ExportMDPlain)
		if err != nil {
			t.Fatalf("Export(md-plain): %v", err)
		}
		want := "# Weekly Standup\n\n**张工:** 早安，今天同步两件事。\n\n**王工:** 好的，请说。\n"
		if string(got) != want {
			t.Fatalf("Export(md-plain) =\n%q\nwant:\n%q", string(got), want)
		}
	})

	t.Run("without speakers", func(t *testing.T) {
		tr := core.Transcript{
			Title: "Notes",
			Segments: []core.TranscriptSegment{
				{Start: 0, End: 2, Text: "First sentence."},
				{Start: 2, End: 4, Text: "Second sentence."},
			},
		}
		got, err := Export(tr, ExportMDPlain)
		if err != nil {
			t.Fatalf("Export(md-plain): %v", err)
		}
		want := "# Notes\n\nFirst sentence. Second sentence.\n"
		if string(got) != want {
			t.Fatalf("Export(md-plain) =\n%q\nwant:\n%q", string(got), want)
		}
	})

	t.Run("clean text preferred", func(t *testing.T) {
		tr := core.Transcript{
			Title: "Cleaned",
			Clean: "Polished paragraph.",
			Segments: []core.TranscriptSegment{
				{Start: 0, End: 2, Text: "um raw text"},
			},
		}
		got, err := Export(tr, ExportMDPlain)
		if err != nil {
			t.Fatalf("Export(md-plain): %v", err)
		}
		want := "# Cleaned\n\nPolished paragraph.\n"
		if string(got) != want {
			t.Fatalf("Export(md-plain) =\n%q\nwant:\n%q", string(got), want)
		}
	})
}

func TestExportASS(t *testing.T) {
	tr := core.Transcript{
		Title:    "Demo Clip",
		Language: "en",
		Speakers: map[string]string{"S1": "Alice"},
		Segments: []core.TranscriptSegment{
			{
				Start:   1.25,
				End:     4.5,
				Speaker: "S1",
				Text:    "This is a fairly long subtitle line that should wrap onto two readable lines in ASS output.",
			},
		},
	}
	gotBytes, err := Export(tr, ExportASS)
	if err != nil {
		t.Fatalf("Export(ass): %v", err)
	}
	got := string(gotBytes)
	for _, want := range []string{
		"[Script Info]",
		"Title: Demo Clip",
		"ScriptType: v4.00+",
		"[V4+ Styles]",
		"Style: Default,",
		"[Events]",
		"Dialogue: 0,0:00:01.25,",
		",Default,Alice,0,0,0,,",
		`\N`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("ASS missing %q in:\n%s", want, got)
		}
	}
}

func TestExportExt(t *testing.T) {
	cases := map[string]string{
		ExportTXT:     "txt",
		ExportMD:      "md",
		ExportMDPlain: "md",
		ExportSRT:     "srt",
		ExportVTT:     "vtt",
		ExportASS:     "ass",
		ExportJSON:    "json",
	}
	for format, want := range cases {
		if got := ExportExt(format); got != want {
			t.Errorf("ExportExt(%q) = %q, want %q", format, got, want)
		}
	}
}
