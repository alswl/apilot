package common

import "time"

type WorkbenchUsageQuery struct {
	View    string `json:"view" query:"view" required:"true" enum:"models,sessions,sync"`
	GroupBy string `json:"group_by,omitempty" query:"group_by" enum:"connection,scope"`
	WorkbenchSyncQuery
}

type WorkbenchUsage struct {
	View              string                `json:"view"`
	From              time.Time             `json:"from"`
	To                time.Time             `json:"to"`
	Timezone          string                `json:"timezone"`
	Coverage          string                `json:"coverage"`
	ModelCaptureSince *time.Time            `json:"model_capture_since,omitempty"`
	Totals            WorkbenchUsageMetrics `json:"totals"`
	TotalGroups       int                   `json:"total_groups"`
	Days              []WorkbenchUsageDay   `json:"days"`
	Groups            []WorkbenchUsageGroup `json:"groups"`
}

type WorkbenchUsageGroup struct {
	Kind           string                `json:"kind"`
	Provider       string                `json:"provider,omitempty"`
	Model          string                `json:"model,omitempty"`
	ConversationID string                `json:"conversation_id,omitempty"`
	ConnectorID    string                `json:"connector_id,omitempty"`
	ConnectionID   string                `json:"connection_id,omitempty"`
	ScopeID        string                `json:"scope_id,omitempty"`
	Totals         WorkbenchUsageMetrics `json:"totals"`
	Days           []WorkbenchUsageDay   `json:"days"`
}

type WorkbenchUsageDay struct {
	Day     string                `json:"day"`
	Metrics WorkbenchUsageMetrics `json:"metrics"`
}

type WorkbenchUsageMetrics struct {
	Coverage        string                 `json:"coverage"`
	Requests        *int64                 `json:"requests" nullable:"true"`
	DispatchUnknown *int64                 `json:"dispatch_unknown,omitempty"`
	InputTokens     *WorkbenchUsageSamples `json:"input_tokens,omitempty"`
	OutputTokens    *WorkbenchUsageSamples `json:"output_tokens,omitempty"`
	Sync            *WorkbenchUsageSync    `json:"sync,omitempty"`
}

type WorkbenchUsageSamples struct {
	Total *int64 `json:"total" nullable:"true"`
	Known int64  `json:"known_samples"`
}

type WorkbenchUsageSync struct {
	Runs              int64                 `json:"runs"`
	Success           int64                 `json:"success"`
	Failed            int64                 `json:"failed"`
	Running           int64                 `json:"running"`
	NoChanges         int64                 `json:"no_changes"`
	PartialRuns       int64                 `json:"partial_runs"`
	RequestsKnownRuns int64                 `json:"requests_known_runs"`
	DurationMS        WorkbenchUsageSamples `json:"duration_ms"`
}

// WorkbenchProviderUsage is the final observation for one upstream round.
type WorkbenchProviderUsage struct {
	Dispatch, Outcome string
	Input, Output     *int64
}
