package normalize

import (
	"sync"
	"testing"
)

// Exercise simultaneous first reads as well as discovery through aliases.
func TestLazyRules(t *testing.T) {
	const id = "testlazy"
	loads := 0
	mu.Lock()
	registry[id] = sync.OnceValue(func() *Language { loads++; return &Language{Code: id} })
	mu.Unlock()
	t.Cleanup(func() { mu.Lock(); delete(registry, id); mu.Unlock() })
	if !Supported(id+"-US") || loads != 0 {
		t.Fatal("discovery must not load the language")
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if got := lookup(id); got == nil || got.Code != id {
				t.Error("missing rule set")
			}
		})
	}
	wg.Wait()
	if loads != 1 {
		t.Fatalf("loaded %d times", loads)
	}
	for _, code := range Languages() {
		if l := lookup(code); l == nil || l.Code != code {
			t.Errorf("wrong rules for %q", code)
		}
	}
}
