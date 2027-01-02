package clusterverdict

// A file of a verdict may be published, so it names a folder by its last part and never by a full
// path, which would hold the name of somebody's home folder. The screen may show the path as it was
// given.

import (
	"path/filepath"
	"strings"
)

// shortName is the last part of the path of a folder.
func shortName(path string) string {
	full, err := filepath.Abs(path)
	if err != nil {
		full = path
	}
	return filepath.Base(full)
}

// shortened is a reason with every path of this folder or file cut to its last part. A reason may
// quote an error about a file, which names the whole path, or the path as it was given.
func shortened(reason, path string) string {
	full, err := filepath.Abs(path)
	if err != nil {
		return reason
	}
	forms := []string{full}
	// Behind a link the same folder has a second path.
	if resolved, err := filepath.EvalSymlinks(full); err == nil {
		forms = append([]string{resolved}, forms...)
	}
	// As given: a relative path can pass through a home folder too. A path of one part names no
	// folder above, and "." would take every dot out of the reason.
	for _, given := range []string{path, filepath.Clean(path)} {
		if strings.ContainsRune(filepath.Clean(given), filepath.Separator) {
			forms = append(forms, given)
		}
	}
	for _, form := range forms {
		reason = strings.ReplaceAll(reason, form, filepath.Base(full))
	}
	return reason
}
