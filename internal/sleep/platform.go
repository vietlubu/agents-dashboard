package sleep

// Platform bundles the operating-system pieces the controller needs. Each OS contributes
// its own defaults; a build with no supported platform gets no-ops.
type Platform struct {
	Inhibitor      Inhibitor
	Sleeper        Sleeper
	DisplaySleeper DisplaySleeper
	Screensaver    ScreensaverStarter
	Idler          Idler
	Media          MediaWatcher
	Processes      ProcessLister
	AgentBusy      func() bool // nil where agents expose no such signal
	Supported      bool
	LidSupported   bool
}

// DefaultPlatform returns the platform pieces for the current build.
func DefaultPlatform() Platform {
	return Platform{
		Inhibitor:      defaultInhibitor(),
		Sleeper:        defaultSleeper(),
		DisplaySleeper: defaultDisplaySleeper(),
		Screensaver:    defaultScreensaver(),
		Idler:          defaultIdler(),
		Media:          defaultMediaWatcher(),
		Processes:      DefaultProcessLister(),
		AgentBusy:      defaultAgentBusy(),
		Supported:      PlatformSupported(),
		LidSupported:   platformLidSupported(),
	}
}
