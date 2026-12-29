// Package testsupport shares fixture checks across tcpview test packages.
package testsupport

import "testing"

// Cleanup runs release now and reports a failure without interrupting later releases.
// Defer the call to preserve the order and receiver of a deferred method.
func Cleanup(t testing.TB, release func() error) {
	t.Helper()
	if err := release(); err != nil {
		t.Errorf("fixture cleanup: %v", err)
	}
}
