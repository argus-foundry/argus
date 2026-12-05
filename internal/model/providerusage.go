package model

// ProviderUsage is the display-only cache snapshot served over REST and local RPC.
type ProviderUsage struct {
	Claude []ClaudeUsageAccount `json:"claude"`
	Codex  *CodexUsageWindow    `json:"codex"`
}

type ClaudeUsageAccount struct {
	Name  string              `json:"name"`
	Label string              `json:"label"`
	Usage *ClaudeUsageWindows `json:"usage,omitempty"`
	// Health is "signed_out", "unreadable" or "duplicate"; omitted when ok.
	// HealthSince (RFC3339) is when that state began. ConfigDir is the
	// account's Claude config directory, set only when signed out or duplicate so the
	// readout can say where to run /login.
	Health      string `json:"health,omitempty"`
	HealthSince string `json:"health_since,omitempty"`
	ConfigDir   string `json:"config_dir,omitempty"`
	// DuplicateOf names the account whose Claude login this one shares
	// (Health == "duplicate" only).
	DuplicateOf string `json:"duplicate_of,omitempty"`
}

// A nil percentage denotes an unavailable window, distinct from 0% used.
// Resets are RFC3339 timestamps, omitted if unavailable.
type ClaudeUsageWindows struct {
	FiveHourPct      *float64 `json:"five_hour_pct,omitempty"`
	FiveHourResetsAt string   `json:"five_hour_resets_at,omitempty"`
	WeeklyPct        *float64 `json:"weekly_pct,omitempty"`
	WeeklyResetsAt   string   `json:"weekly_resets_at,omitempty"`
}

// CodexUsageWindow describes the default account's weekly window only.
type CodexUsageWindow struct {
	WeeklyPct      float64 `json:"weekly_pct"`
	WeeklyResetsAt string  `json:"weekly_resets_at,omitempty"`
	LastProbedAt   string  `json:"last_probed_at,omitempty"`
}
