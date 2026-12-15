package app

import (
	"runtime/debug"
	"runtime/metrics"
	"time"

	"github.com/egoist/mygo/ui"
)

// A burst of navigation can finish just below the next GC goal. Once the
// window stops drawing, unused layout and rendering buffers could then stay
// resident until the runtime's next periodic collection.
type heapTrim struct {
	cancel    func()
	lastInput time.Time
	lastTrim  time.Time
}

func (h *heapTrim) stop() {
	if h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
}

func (a *App) scheduleHeapTrim() {
	if a.win != nil && a.mainCtx != nil {
		a.heapTrim.schedule(a.mainCtx, trimLargeHeap)
	}
}

// One pending check per burst, postponed by input without allocating timers
// for every keystroke. Never collect on a periodic timer or during navigation.
func (h *heapTrim) schedule(c *ui.Context, trim func() bool) {
	const quiet = 2500 * time.Millisecond
	h.lastInput = c.Now()
	if h.cancel != nil {
		return
	}
	var check func()
	check = func() {
		now := c.Now()
		if wait := quiet - now.Sub(h.lastInput); wait > 0 {
			h.cancel = c.After(wait, check)
			return
		}
		h.cancel = nil
		if now.Sub(h.lastTrim) >= 12*time.Second && trim() {
			h.lastTrim = now
		}
	}
	h.cancel = c.After(quiet, check)
}

func trimLargeHeap() bool {
	// Look for substantial free pages or growth above the last live set.
	// No process-wide memory limit: a large open file can legitimately
	// need more memory than an entire space of small notes.
	samples := []metrics.Sample{
		{Name: "/memory/classes/heap/free:bytes"},
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/gc/heap/live:bytes"},
	}
	metrics.Read(samples)
	if samples[0].Value.Uint64()+samples[1].Value.Uint64() < samples[2].Value.Uint64()+(48<<20) {
		return false
	}
	go debug.FreeOSMemory()
	return true
}
