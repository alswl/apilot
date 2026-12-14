package common

type WorkbenchBYOKConfigInput struct {
	Endpoint   string `json:"endpoint" maxLength:"128"`
	Model      string `json:"model" maxLength:"64"`
	Credential string `json:"credential,omitempty" writeOnly:"true" maxLength:"1024"`
}

// WorkbenchBYOKConfigRecord is storage-only. The credential reference is never
// projected through the Workbench API.
type WorkbenchBYOKConfigRecord struct {
	Endpoint      string
	Model         string
	CredentialRef string
}

type WorkbenchBYOKStatus struct {
	State     string            `json:"state"`
	Provider  string            `json:"provider"`
	Protocol  string            `json:"protocol"`
	Endpoint  string            `json:"endpoint,omitempty"`
	Model     string            `json:"model,omitempty"`
	LatestRun *WorkbenchBYOKRun `json:"latest_run,omitempty"`
}

type WorkbenchBYOKRunInput struct {
	Purpose      string `json:"purpose" enum:"connection_check,task_state"`
	AllowEgress  bool   `json:"allow_egress"`
	DelegationID string `json:"delegation_id,omitempty" maxLength:"128"`
	ObjectID     string `json:"object_id,omitempty" maxLength:"128"`
	DesiredState string `json:"desired_state,omitempty" enum:"open,done"`
}

type WorkbenchBYOKRun struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Code       string `json:"code,omitempty"`
	ProposalID string `json:"proposal_id,omitempty"`
}
