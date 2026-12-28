package store

import (
	"errors"
	"os"
)

const (
	maxClosingFiles = 2
	maxClosingBytes = 64 << 20
)

// closeResult releases a segment's logical byte reservation after final close.
type closeResult struct {
	file *os.File
	err  error
}

// retirement tracks detached files under the archive mutex. Only workers send results.
type retirement struct {
	done    chan closeResult
	pending map[*os.File]int64 // One reservation per detached handle, including empty files.
	late    error
}

// reservedBytes sums at most two reservations under the writer lock.
func (r *retirement) reservedBytes() int64 {
	var total int64
	for _, size := range r.pending {
		total += size
	}
	return total
}

// collect waits for exactly n completions, preserving errors until the writer reports them.
func (r *retirement) collect(n int) {
	for range n {
		result := <-r.done
		delete(r.pending, result.file)
		r.late = errors.Join(r.late, result.err)
	}
}

// report consumes completed failures once without blocking on unfinished closes.
func (r *retirement) report() error {
	r.collect(len(r.done))
	err := r.late
	r.late = nil
	return err
}

// newRetirement reserves one completion slot per worker so a close never waits on the writer.
func newRetirement() retirement {
	return retirement{
		done:    make(chan closeResult, maxClosingFiles),
		pending: make(map[*os.File]int64, maxClosingFiles),
	}
}
