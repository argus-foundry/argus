package config

// DefaultBoardPort is the embedded Takk listener's default loopback port. 7745
// is avoided because Plannotator's daemon commonly holds it.
const DefaultBoardPort = 7746

// BoardConfig selects the Takk endpoint. URL overrides the embedded listener.
// Theme is the embedded Takk's initial web theme; a theme Takk has saved in its
// own data directory wins over it.
type BoardConfig struct {
	Port      int    `toml:"port"`
	Theme     string `toml:"theme"`
	URL       string `toml:"url"`
	TokenFile string `toml:"token_file"`
	HumanName string `toml:"human_name"`
}
