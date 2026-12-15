package common

type WorkbenchBYOKConfigInput struct {
	Provider        string `json:"provider,omitempty" maxLength:"64"`
	Endpoint        string `json:"endpoint" maxLength:"512"`
	TokenLimitField string `json:"token_limit_field,omitempty" enum:"max_tokens,max_completion_tokens"`
	Model           string `json:"model" maxLength:"128"`
	Credential      string `json:"credential,omitempty" writeOnly:"true" maxLength:"1024"`
}

// WorkbenchBYOKConfigRecord is storage-only. The credential reference is never
// projected through the Workbench API.
type WorkbenchBYOKConfigRecord struct {
	ConfigVersion   string
	Provider        string
	TokenLimitField string
	Endpoint        string
	Model           string
	CredentialRef   string
}

type WorkbenchBYOKStatus struct {
	ConfigVersion   string            `json:"config_version,omitempty" doc:"Opaque configuration version. Echo it when approving an assistant run."`
	TokenLimitField string            `json:"token_limit_field,omitempty"`
	State           string            `json:"state"`
	Provider        string            `json:"provider"`
	Protocol        string            `json:"protocol"`
	Endpoint        string            `json:"endpoint,omitempty"`
	Model           string            `json:"model,omitempty"`
	LatestRun       *WorkbenchBYOKRun `json:"latest_run,omitempty"`
}

type AssistantMessage struct {
	Role    string `json:"role" enum:"user,assistant"`
	Content string `json:"content"`
}

type WorkbenchBYOKRunInput struct {
	ConfigVersion   string             `json:"config_version,omitempty" maxLength:"32" doc:"Required for assistant_chat. Use the version shown when approving egress. A stale version returns HTTP 409 STALE_REVISION."`
	Messages        []AssistantMessage `json:"messages,omitempty" maxItems:"24"`
	Purpose         string             `json:"purpose" enum:"connection_check,task_state,short_intent,assistant_chat"`
	AllowEgress     bool               `json:"allow_egress"`
	AllowTaskLookup bool               `json:"allow_task_lookup,omitempty" doc:"For assistant_chat without object_id. Approves sharing queried task titles, states, source types and temporary source references with the approved Provider."`
	DelegationID    string             `json:"delegation_id,omitempty" maxLength:"128"`
	ObjectID        string             `json:"object_id,omitempty" maxLength:"128"`
	Intent          string             `json:"intent,omitempty"`
	DesiredState    string             `json:"desired_state,omitempty" enum:"open,done"`
}

type WorkbenchIntentQuestion struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
}

type WorkbenchIntentAudit struct {
	Provider               string   `json:"provider"`
	Endpoint               string   `json:"endpoint"`
	Model                  string   `json:"model"`
	SourceFields           []string `json:"source_fields"`
	ObservedState          string   `json:"observed_state"`
	ApprovedProviderFields []string `json:"approved_provider_fields"`
}

type WorkbenchAssistantAudit struct {
	Provider string   `json:"provider"`
	Host     string   `json:"host"`
	Fields   []string `json:"fields"`
}

type WorkbenchBYOKRun struct {
	Reply          string                   `json:"reply,omitempty"`
	AssistantAudit *WorkbenchAssistantAudit `json:"assistant_audit,omitempty" doc:"Published only after the upstream request has been written successfully."`
	Question       *WorkbenchIntentQuestion `json:"question,omitempty"`
	Audit          *WorkbenchIntentAudit    `json:"audit,omitempty"`
	ID             string                   `json:"id"`
	Status         string                   `json:"status"`
	Code           string                   `json:"code,omitempty"`
	ProposalID     string                   `json:"proposal_id,omitempty"`
}
