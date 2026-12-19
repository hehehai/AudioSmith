package main

import (
	"fmt"
	"testing"
)

func refWordState(w raWord, pos float64) int {
	switch {
	case pos >= w.Start && pos < w.End:
		return 1
	case pos >= w.End:
		return 2
	default:
		return 0
	}
}

func TestLongformReadAlongBlockState(t *testing.T) {
	// 100 words spanning 4 blocks (32, 32, 32, 4), including gaps and a zero-duration word.
	words := make([]raWord, 100)
	at := 0.0
	for i := range words {
		dur := 0.25
		if i == 31 || i == 64 {
			dur = 0 // zero-duration word on block boundary
		}
		words[i] = raWord{Text: fmt.Sprintf("w%d", i), Start: at, End: at + dur}
		at += dur
		if i%10 == 5 {
			at += 0.15 // pause between words
		}
	}
	if !raWordsMonotonic(words) {
		t.Fatal("expected monotonic word timings")
	}

	positions := []float64{-1, 0, 0.01, 0.249, 0.25, 1.5, 1.55, words[31].Start, words[32].Start + 0.1, words[64].Start, at - 0.01, at, at + 1}
	for _, pos := range positions {
		cur := evalRaCursor(words, pos)
		for bStart := 0; bStart < len(words); bStart += alignFollowBlockSize {
			bEnd := min(bStart+alignFollowBlockSize, len(words))
			st := evalRaBlockCursor(bStart, bEnd, cur)
			for bi := 0; bi < bEnd-bStart; bi++ {
				wi := bStart + bi
				got := st.wordState(bi)
				want := refWordState(words[wi], pos)
				if got != want {
					t.Fatalf("pos=%.3f word[%d] (%.3f..%.3f): got state %d, want %d (cur=%+v st=%+v)",
						pos, wi, words[wi].Start, words[wi].End, got, want, cur, st)
				}
			}
		}
	}

	// Within the same word, cursor stays identical (0 downstream block notifications).
	posA := words[40].Start + 0.05
	posB := words[40].Start + 0.15
	curA := evalRaCursor(words, posA)
	curB := evalRaCursor(words, posB)
	if curA != curB {
		t.Fatalf("within-word ticks changed cursor: %+v vs %+v", curA, curB)
	}

	// Advancing to the next word inside block 1 (words 32..63) changes ONLY block 1.
	posNext := words[41].Start + 0.05
	curNext := evalRaCursor(words, posNext)
	changedBlocks := 0
	for bStart := 0; bStart < len(words); bStart += alignFollowBlockSize {
		bEnd := min(bStart+alignFollowBlockSize, len(words))
		if evalRaBlockCursor(bStart, bEnd, curA) != evalRaBlockCursor(bStart, bEnd, curNext) {
			changedBlocks++
		}
	}
	if changedBlocks != 1 {
		t.Fatalf("advancing one word changed %d blocks, want 1", changedBlocks)
	}
}

func TestLongformReadAlongNonMonotonicFallback(t *testing.T) {
	// Overlapping forced-aligner timestamps must fall back cleanly and match per-word states.
	words := []raWord{
		{Text: "a", Start: 0.0, End: 0.4},
		{Text: "b", Start: 0.3, End: 0.7}, // overlaps with "a"
		{Text: "c", Start: 0.7, End: 1.0},
	}
	if raWordsMonotonic(words) {
		t.Fatal("overlapping words should not be flagged monotonic")
	}
	bMin, bMax := raWordsBounds(words)
	for _, pos := range []float64{-1, 0.0, 0.2, 0.35, 0.5, 0.7, 0.85, 1.0, 1.5} {
		st := evalRaBlockPos(words, pos, bMin, bMax)
		for i, w := range words {
			if got, want := st.wordState(i), refWordState(w, pos); got != want {
				t.Fatalf("pos=%.2f word[%d]: got %d want %d", pos, i, got, want)
			}
		}
	}
}
