package common

import "time"

type WorkbenchAgentStateAction struct {
	ObjectID string `json:"object_id"`
	State    string `json:"state" enum:"open,done"`
}

type WorkbenchAgentTaskFacts struct {
	ObjectID     string `json:"object_id"`
	ConnectionID string `json:"connection_id"`
	State        string `json:"state"`
}

type WorkbenchAgentControlItem struct {
	Action               WorkbenchAgentStateAction `json:"action"`
	ConnectionID         string                    `json:"connection_id"`
	ConnectionVersion    int64                     `json:"connection_version"`
	AuthorizationVersion string                    `json:"authorization_version,omitempty"`
	MappingRevision      int64                     `json:"mapping_revision,omitempty"`
	SourceKind           string                    `json:"source_kind"`
	Before               string                    `json:"before"`
	TargetVersion        string                    `json:"target_version"`
	RequestID            string                    `json:"request_id"`
	Failure              string                    `json:"failure,omitempty"`
	Reversible           bool                      `json:"reversible"`
}

type WorkbenchAgentControlProposal struct {
	IntentAudit      *WorkbenchIntentAudit       `json:"intent_audit,omitempty"`
	ReviewScope      string                      `json:"review_scope,omitempty"`
	ReviewStale      bool                        `json:"review_stale,omitempty"`
	ID               string                      `json:"id"`
	Revision         int                         `json:"revision"`
	Digest           string                      `json:"digest"`
	Status           string                      `json:"status"`
	Impact           string                      `json:"impact"`
	CumulativeWrites int                         `json:"cumulative_writes"`
	Items            []WorkbenchAgentControlItem `json:"items"`
	ExpiresAt        time.Time                   `json:"expires_at"`
	DecidedAt        *time.Time                  `json:"decided_at,omitempty"`
	Decision         string                      `json:"decision,omitempty"`
	Reason           string                      `json:"reason,omitempty"`
}

type WorkbenchAgentControlOutcome struct {
	RequestID string `json:"request_id"`
	Status    string `json:"status"`
	Phase     string `json:"phase,omitempty"`
}

type WorkbenchAgentControlResult struct {
	Proposal WorkbenchAgentControlProposal  `json:"proposal"`
	Outcomes []WorkbenchAgentControlOutcome `json:"outcomes"`
}

// WorkbenchAgentControlDelegation is the host-owned durable authorization ledger.
type WorkbenchAgentControlDelegation struct {
	ID        string                          `json:"id"`
	Objects   []string                        `json:"objects"`
	Proposals []WorkbenchAgentControlProposal `json:"proposals"`
	History   []WorkbenchAgentControlProposal `json:"history,omitempty"`
}
