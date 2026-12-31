package testsupport

import "math"

// Uint8 checks that a fixture field fits one byte before encoding.
func Uint8(n int) uint8 {
	if n < 0 || n > math.MaxUint8 {
		panic("fixture value outside uint8")
	}
	return uint8(n)
}

// Uint16 rejects values that would wrap a port or an option length.
func Uint16(n int) uint16 {
	if n < 0 || n > math.MaxUint16 {
		panic("fixture value outside uint16")
	}
	return uint16(n)
}

// Uint32 checks a record length or sequence number on both 32-bit and 64-bit hosts.
func Uint32(n int) uint32 {
	if n < 0 || int64(n) > math.MaxUint32 {
		panic("fixture value outside uint32")
	}
	return uint32(n)
}

// Count rejects negative fixture counts before comparison with unsigned counters.
func Count(n int) uint64 {
	if n < 0 {
		panic("negative fixture count")
	}
	return uint64(n)
}
