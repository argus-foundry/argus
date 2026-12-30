package profiles

import "slices"

// Known reports whether name is the canonical "default" (or empty) or a profile
// found in libraryDir.
func Known(libraryDir, name string) bool {
	if name == "" || name == "default" {
		return true
	}
	loader := &Loader{LibraryDir: libraryDir}
	return slices.Contains(loader.Discover(), name)
}
