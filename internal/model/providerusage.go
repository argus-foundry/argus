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
