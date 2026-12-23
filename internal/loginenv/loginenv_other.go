//go:build !darwin

package loginenv

// Apply does nothing: the minimal environment it repairs is launchd's.
func Apply() {}
