package store

import "errors"

const (
	maxClosingFiles = 2
	maxClosingBytes = 64 << 20
)

// closeResult releases a segment's logical byte reservation after final close.
type closeResult struct {
	size int64
	err  error
}

// retirement tracks detached files under the archive mutex. Only workers send results.
type retirement struct {
	done  chan closeResult
	count int
	bytes int64
	late  error
}

// collect waits for exactly n completions, preserving errors until the writer reports them.
func (r *retirement) collect(n int) {
	for range n {
		result := <-r.done
		r.bytes -= result.size
		r.count--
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
	return retirement{done: make(chan closeResult, maxClosingFiles)}
}
