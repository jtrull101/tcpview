//go:build unix && !linux

package store

import "os"

// openSectionReadOnly opens a nonblocking read handle without the Linux access-time option.
func openSectionReadOnly(open sectionOpener, name string) (*os.File, error) {
	return open(name, sectionReadFlags, 0)
}
