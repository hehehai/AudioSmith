package jobs

import (
	"context"
	"fmt"
	"slices"
	"testing"
)

// Measure a dispatcher pass with a batch already waiting or queued. A high-priority
// hold takes the available slot so the queue stays the same for every pass.
func BenchmarkDispatch(b *testing.B) {
	for _, mode := range []string{"waiting1024", "queued1024-busy", "queued1024-free"} {
		b.Run(mode, func(b *testing.B) {
			s := New(Options{Store: NewMemStore()})
			s.Register("work", newGate())
			s.started = true // dispatch synchronously, without the loop
			defer func() { s.started = false; s.holds = nil; s.Close() }()
			for i := range 1024 {
				id := fmt.Sprintf("job-%04d", i)
				st := StateQueued
				if mode == "waiting1024" {
					st = StateWaiting
				}
				e := &entry{job: Job{ID: id, State: st, Spec: spec(id, LaneGPU, 0)}}
				s.jobs[id] = e
				if st == StateQueued {
					s.ready[id] = e
				}
			}
			busy := mode == "queued1024-busy"
			h := &hold{lane: LaneGPU, prio: PriorityInteractive}
			s.holds = map[*hold]struct{}{h: {}}
			b.ReportAllocs()
			for b.Loop() {
				if busy {
					s.running[LaneGPU] = 1
				} else {
					s.running[LaneGPU] = 0
					h.running, h.started = false, make(chan struct{})
				}
				s.dispatch()
				if h.running == busy {
					b.Fatal("wrong slot use")
				}
			}
		})
	}
}

// history models already decoded rows from an ordered Store query; no SQL.
type history struct {
	Store
	rows []Job
}

func (h history) LoadJobs(context.Context, Filter) ([]Job, error) { return slices.Clone(h.rows), nil }

func BenchmarkHistoryList(b *testing.B) {
	rows := make([]Job, 4096)
	for i := range rows {
		rows[i] = Job{ID: fmt.Sprintf("job-%04d", i), State: StateSucceeded}
	}
	s := New(Options{Store: history{rows: rows}})
	defer s.Close()
	for _, j := range rows[len(rows)-200:] {
		s.jobs[j.ID] = &entry{job: j}
	}
	f := Filter{States: []State{StateSucceeded}, Limit: 50}
	b.ReportAllocs()
	for b.Loop() {
		if js, err := s.List(b.Context(), f); err != nil || len(js) != f.Limit {
			b.Fatal(len(js), err)
		}
	}
}

func BenchmarkGraphFanout(b *testing.B) {
	nodes := []Node{{Key: "root", Spec: spec("root", LaneGPU, 0)}}
	for i := range 1024 {
		nodes = append(nodes, Node{Key: fmt.Sprintf("leaf-%04d", i), Spec: Spec{Kind: "work", Lane: LaneCPU, After: []string{"root"}}})
	}
	b.ReportAllocs()
	for b.Loop() {
		s := New(Options{Store: NewMemStore()})
		ids, err := s.SubmitGraph(b.Context(), nodes)
		if err != nil {
			b.Fatal(err)
		}
		if err := s.Cancel(b.Context(), ids["root"]); err != nil {
			b.Fatal(err)
		}
		if err := s.Close(); err != nil {
			b.Fatal(err)
		}
	}
}
