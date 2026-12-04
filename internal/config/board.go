package config

// BoardConfig selects the Takk endpoint. URL overrides the embedded listener.
type BoardConfig struct {
	Port      int    `toml:"port"`
	URL       string `toml:"url"`
	TokenFile string `toml:"token_file"`
	HumanName string `toml:"human_name"`
	Backend   string `toml:"backend"` // Staged rollout selector, consumed by the adapter.
}
