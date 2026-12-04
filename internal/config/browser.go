package config

import "fmt"

// BrowserConfig bounds the lifetime of idle, Argus-owned browser jobs.
type BrowserConfig struct {
	IdleTimeoutSeconds int `toml:"idle_timeout_seconds"`
}

func (b BrowserConfig) Validate() error {
	if b.IdleTimeoutSeconds < 60 || b.IdleTimeoutSeconds > 3600 {
		return fmt.Errorf("browser.idle_timeout_seconds must be between 60 and 3600")
	}
	return nil
}
