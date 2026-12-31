package testsupport

import (
	cryptorand "crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"math/big"
	"math/rand/v2"
)

// Samples produces deterministic fixtures for a single test.
type Samples struct {
	input io.Reader
}

// NewSamples starts an independent stream for a public test seed.
func NewSamples(seed byte) Samples {
	return Samples{input: rand.NewChaCha8([32]byte{seed})}
}

// Index draws uniformly from [0, limit) and panics on an invalid bound or a failed fixture read.
func (s Samples) Index(limit int) int {
	value, err := cryptorand.Int(s.input, big.NewInt(int64(limit)))
	if err != nil {
		panic(fmt.Errorf("sample index: %w", err))
	}
	return int(value.Int64())
}

// Fill populates a complete fixture or panics before partial data can be used.
func (s Samples) Fill(data []byte) {
	if _, err := io.ReadFull(s.input, data); err != nil {
		panic(fmt.Errorf("sample bytes: %w", err))
	}
}

// Port spans all 16 bits, including the wildcard value zero.
func (s Samples) Port() uint16 {
	var data [2]byte
	s.Fill(data[:])
	return binary.BigEndian.Uint16(data[:])
}
