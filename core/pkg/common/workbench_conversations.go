package common

// WorkbenchConversationScope also carries server-resolved provenance. Only the
// owning task ID and entry kind are accepted over the local API.
type WorkbenchConversationScope struct {
	Context      string
	TaskID       string
	ConnectionID string
	SourceKind   string
}

type WorkbenchConversation struct {
	ID           string `json:"id"`
	Context      string `json:"context" enum:"workbench,task"`
	TaskID       string `json:"task_id,omitempty"`
	Revision     int64  `json:"revision"`
	Title        string `json:"title,omitempty"`
	TitlePending bool   `json:"title_pending"`
	UpdatedAt    int64  `json:"updated_at" doc:"Last activity in Unix milliseconds."`
}

type WorkbenchConversationTurn struct {
	Sequence int64  `json:"sequence"`
	Question string `json:"question"`
	Reply    string `json:"reply"`
}

type WorkbenchConversationDetail struct {
	Conversation WorkbenchConversation       `json:"conversation"`
	Turns        []WorkbenchConversationTurn `json:"turns"`
	Before       int64                       `json:"before,omitempty" doc:"Cursor for older turns; omit when history is exhausted."`
}

type WorkbenchConversationSend struct {
	RequestID        string `json:"request_id" minLength:"1" maxLength:"128"`
	ClientID         string `json:"client_id" minLength:"1" maxLength:"128" doc:"Opaque owner for polling, cancellation and lease renewal."`
	ExpectedRevision int64  `json:"expected_revision" minimum:"0"`
	Message          string `json:"message" minLength:"1" maxLength:"8192"`
	ConfigVersion    string `json:"config_version" minLength:"1" maxLength:"32"`
	AllowEgress      bool   `json:"allow_egress"`
	AllowTaskLookup  bool   `json:"allow_task_lookup,omitempty"`
	AllowTitleEgress bool   `json:"allow_title_egress,omitempty" doc:"Permit one title attempt using a bounded excerpt of this first message with the same approved provider."`
}

type WorkbenchConversationRequest struct {
	ID         string `json:"id"`
	Revision   int64  `json:"revision"`
	Status     string `json:"status" enum:"running,succeeded,failed,cancelled,interrupted"`
	Code       string `json:"code,omitempty"`
	LeaseUntil int64  `json:"lease_until,omitempty" doc:"Unix milliseconds. Renew the lease before this time while the originating UI still owns the reply."`
}
