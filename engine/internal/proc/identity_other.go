//go:build unix && !linux && !darwin

package proc

// Without a stable process identity, startup can only prove absence.
func processIdentity(int) string { return "" }
