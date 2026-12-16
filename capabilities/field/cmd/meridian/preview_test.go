package main

import (
	"platformfield"
	"testing"
)

func TestPreviewCoalescesWithoutWaiting(t *testing.T) {
	p := newPreview()
	for i := range 1000000 {
		p.show(field.Sample{Binding: 7, Sequence: uint64(i + 1), AtUS: int64(i)*1000 + 1, Value: int64(i), Quality: field.Good}, false)
	}
	if len(p.frames) != 1 {
		t.Fatal("unbounded backlog")
	}
	frame := <-p.frames
	if frame.sample.Sequence != 999801 || frame.stable {
		t.Fatalf("not the last due display point: %+v", frame)
	}
	last := field.Sample{Sequence: 1000001, AtUS: 1000000001, Value: 50000, Quality: field.Good}
	p.show(last, false)
	last.AtUS++
	last.Sequence++
	p.show(last, true)
	if got := <-p.frames; !got.stable || got.sample != last {
		t.Fatal("terminal value dropped")
	}
}
