package testsupport

import "path/filepath"

// StagedPath resolves a caller-owned fixture before a child changes working directory.
func StagedPath(name string) (string, error) {
	// Abs cleans parent steps. A preceding symlink must be followed first.
	target, err := filepath.EvalSymlinks(name)
	if err != nil {
		return "", err
	}
	return filepath.Abs(target)
}
