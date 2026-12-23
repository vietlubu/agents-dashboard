//go:build !darwin

package sleep

// defaultAgentBusy is nil: only macOS reads the agents' own keep-awake assertions.
func defaultAgentBusy() func() bool { return nil }
