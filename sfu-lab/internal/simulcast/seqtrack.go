package simulcast

type seqTracker struct {
	started bool
	last    uint16
	lost    uint64
}

func (t *seqTracker) accept(seq uint16) bool {
	if t.started {
		gap := seq - t.last
		if gap == 0 || gap >= 0x8000 {
			return false
		}
		if gap > 1 {
			t.lost += uint64(gap - 1)
		}
	}
	t.started = true
	t.last = seq
	return true
}
