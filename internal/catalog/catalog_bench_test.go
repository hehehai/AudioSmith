package catalog

import "testing"

func BenchmarkCatalog(b *testing.B) {
	c := Builtin()
	b.Run("Studio", func(b *testing.B) {
		for b.Loop() {
			c.RecommendedFor(WorkflowStudio, "en", nil)
		}
	})
	b.Run("Story", func(b *testing.B) {
		for b.Loop() {
			c.RecommendedFor(WorkflowStory, "zh-Hans", []string{"vi", "en"}, UseDirectedClone)
		}
	})
	b.Run("STT", func(b *testing.B) {
		for b.Loop() {
			c.STTFor("vi-VN", false)
		}
	})
	b.Run("Labels", func(b *testing.B) {
		for b.Loop() {
			c.Labels(TaskTTS)
		}
	})
	b.Run("Search", func(b *testing.B) {
		entries := c.ForTask(TaskTTS)
		for b.Loop() {
			for i := range entries {
				entries[i].Matches("Qwen3 clone")
			}
		}
	})
}
