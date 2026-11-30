package simulcast

import "testing"

func TestSeqTrackerRejectsDuplicatesBeforeCounting(t *testing.T) {
	var tr seqTracker
	accepted := 0
	for _, s := range []uint16{17601, 17601, 17601, 17602, 17601, 17602, 17603} {
		if tr.accept(s) {
			accepted++
		}
	}
	if accepted != 3 {
		t.Fatalf("a packet seen many times must count once, accepted %d of 7, want 3", accepted)
	}
	if tr.lost != 0 {
		t.Fatalf("no packet is missing, lost=%d", tr.lost)
	}
}

func TestSeqTrackerCountsGapsAndWrap(t *testing.T) {
	var tr seqTracker
	for _, s := range []uint16{65534, 65535, 2} {
		if !tr.accept(s) {
			t.Fatalf("seq %d is new and must be accepted", s)
		}
	}
	if tr.lost != 2 {
		t.Fatalf("65535 -> 2 skips 0 and 1, lost=%d want 2", tr.lost)
	}
}
