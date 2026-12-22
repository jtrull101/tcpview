//go:build !linux && !darwin && !windows

package export

import (
	"errors"
	"os"
)

// renameExclusive selects exclusive linking on systems without a native adapter.
func renameExclusive(*os.Root, string, string) error { return errors.ErrUnsupported }
