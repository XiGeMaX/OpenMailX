package windowconfig

const outerMargin = 32

// Config describes the logical window size expected by the desktop host.
type Config struct {
	Width     int
	Height    int
	MinWidth  int
	MinHeight int
}

func preferred() Config {
	return Config{
		Width:     1440,
		Height:    920,
		MinWidth:  960,
		MinHeight: 620,
	}
}

// fitToWorkArea keeps a logical window inside a monitor work area. The desktop
// host scales these values by the monitor DPI, so the work area is converted
// back to logical pixels before the bounds are applied.
func fitToWorkArea(config Config, workWidth, workHeight int, dpi uint) Config {
	if workWidth <= 0 || workHeight <= 0 {
		return config
	}
	if dpi == 0 {
		dpi = 96
	}

	availableWidth := workWidth*96/int(dpi) - outerMargin*2
	availableHeight := workHeight*96/int(dpi) - outerMargin*2
	if availableWidth > 0 {
		config.Width = min(config.Width, availableWidth)
	}
	if availableHeight > 0 {
		config.Height = min(config.Height, availableHeight)
	}

	config.MinWidth = min(config.MinWidth, config.Width)
	config.MinHeight = min(config.MinHeight, config.Height)
	return config
}
