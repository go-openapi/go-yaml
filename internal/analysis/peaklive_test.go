// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package analysis

import (
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"testing"
	"time"
)

// peakLive reports the high-water mark of the live heap while work runs.
//
// HeapAlloc counts garbage the collector has not reached yet, so sampling it
// measures allocation rate rather than liveness. /gc/heap/live:bytes is the
// live heap as of the last collection, and turning the collector up to run
// almost continuously makes that a fair reading of the peak. Slow on purpose.
// peakLiveMax is the largest peak seen over several runs of the same work.
//
// /gc/heap/live:bytes moves when a cycle ends, so a run reports the largest live
// figure a collection happened to catch, and taking the largest of several runs
// stops a run that missed the peak from setting the figure. A run can also read
// high: a collection counts what is allocated during its mark as live, so a cycle
// that ends while the work allocates fast counts garbage. On citm_catalog's typed
// decode, 40 single runs read 1.18x to 1.24x the decoded value with one at 1.39x,
// and the largest of five read up to 2.1x. Use peakLiveMedian to hold a figure to
// a cap.
//
// Read one run and it lies by tens of percent in either direction. A 24% saving
// from sizing the node arena small was read off single runs and turned out,
// once it was repeated, to be nothing at all.
func peakLiveMax(runs int, work func()) uint64 {
	var most uint64
	for range runs {
		most = max(most, peakLive(work))
	}

	return most
}

// peakLiveMedian is the median peak over several runs of the same work. One run
// that missed the peak or counted garbage moves it no further than its neighbour.
func peakLiveMedian(runs int, work func()) uint64 {
	peaks := make([]uint64, runs)
	for i := range runs {
		peaks[i] = peakLive(work)
	}
	slices.Sort(peaks)

	return peaks[runs/2]
}

// peakLiveRuns is how many runs a reported peak is taken over. Five holds the
// smaller workloads to a couple of percent between runs and keeps the tables
// that use it inside half a minute; -short takes one and reports a figure worth
// nothing, which is what -short is for.
func peakLiveRuns() int {
	if testing.Short() {
		return 1
	}

	return 5
}

func peakLive(work func()) uint64 {
	old := debug.SetGCPercent(1)
	defer debug.SetGCPercent(old)

	runtime.GC()

	sample := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	read := func() uint64 {
		metrics.Read(sample)

		return sample[0].Value.Uint64()
	}

	base := read()
	var peak uint64

	done := make(chan struct{})
	go func() {
		defer close(done)
		work()
	}()

	for {
		select {
		case <-done:
			if v := read(); v > peak {
				peak = v
			}
			if peak < base {
				return 0
			}

			return peak - base
		default:
			if v := read(); v > peak {
				peak = v
			}
			time.Sleep(50 * time.Microsecond)
		}
	}
}
