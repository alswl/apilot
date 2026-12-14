package server

import (
	"context"
	"net/http"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/danielgtaylor/huma/v2"
)

type WorkbenchAgentProposalPath struct {
	Delegation string `path:"delegation_id"`
	Proposal   string `path:"proposal_id"`
}

type workbenchAgentProposalInput struct {
	WorkbenchAgentProposalPath
	Body struct {
		Actions []common.WorkbenchAgentStateAction `json:"actions" minItems:"1" maxItems:"16"`
	}
}

type workbenchAgentDecisionInput struct {
	WorkbenchAgentProposalPath
	Body struct {
		Digest  string `json:"digest" minLength:"1"`
		Approve bool   `json:"approve"`
	}
}

type workbenchAgentRevisionInput struct {
	WorkbenchAgentProposalPath
	Body struct {
		Digest  string                             `json:"digest" minLength:"1"`
		Actions []common.WorkbenchAgentStateAction `json:"actions" minItems:"1" maxItems:"16"`
	}
}

type workbenchAgentRecoveryInput struct {
	WorkbenchAgentProposalPath
	Body struct {
		RequestID  string `json:"request_id" minLength:"1"`
		RecoveryID string `json:"recovery_id" minLength:"1" maxLength:"128"`
	}
}

type workbenchAgentDelegationInput struct {
	ObjectIDs []string `json:"object_ids" minItems:"1" maxItems:"16"`
}

// This is the human host surface on the existing local Unix socket. The
// in-process agent capability has no HTTP transport or human decision methods.
func registerWorkbenchAgentControl(api huma.API, s *services.Service) {
	const base = workbenchPath + "/agent-delegations"
	const proposal = base + "/{delegation_id}/proposals/{proposal_id}"
	statuses := []int{400, 403, 404, 409}
	registerWorkbench(api, http.MethodPost, base, "createWorkbenchAgentDelegation", "Authorize a bounded task delegation", "Agent control", statuses,
		func(in *workbenchBody[workbenchAgentDelegationInput]) (workbenchResultID, error) {
			id, err := s.CreateWorkbenchAgentDelegation(in.Body.ObjectIDs)
			return workbenchResultID{ID: id}, err
		})
	registerWorkbenchContext(api, http.MethodPut, proposal, "proposeWorkbenchAgentControl", "Submit a typed proposal in a delegation", "Agent control", statuses,
		func(ctx context.Context, in *workbenchAgentProposalInput) (common.WorkbenchAgentControlResult, error) {
			access, err := s.WorkbenchAgentAccess(in.Delegation)
			if err != nil {
				return common.WorkbenchAgentControlResult{}, err
			}
			return access.Propose(ctx, in.Proposal, in.Body.Actions)
		})
	registerWorkbench(api, http.MethodGet, proposal, "getWorkbenchAgentProposal", "Read a proposal and per-item outcomes", "Agent control", statuses,
		func(in *WorkbenchAgentProposalPath) (common.WorkbenchAgentControlResult, error) {
			return s.WorkbenchAgentProposal(in.Delegation, in.Proposal)
		})
	registerWorkbenchContext(api, http.MethodPost, proposal+"/decision", "decideWorkbenchAgentProposal", "Confirm or cancel a reviewed proposal", "Agent control", statuses,
		func(ctx context.Context, in *workbenchAgentDecisionInput) (common.WorkbenchAgentControlResult, error) {
			return s.DecideWorkbenchAgentProposal(ctx, in.Delegation, in.Proposal, in.Body.Digest, in.Body.Approve)
		})
	registerWorkbenchContext(api, http.MethodPost, proposal+"/revision", "reviseWorkbenchAgentProposal", "Refresh or narrow a proposal and require new review", "Agent control", statuses,
		func(ctx context.Context, in *workbenchAgentRevisionInput) (common.WorkbenchAgentControlResult, error) {
			return s.ReviseWorkbenchAgentProposal(ctx, in.Delegation, in.Proposal, in.Body.Digest, in.Body.Actions)
		})
	registerWorkbenchContext(api, http.MethodPost, proposal+"/reconcile", "reconcileWorkbenchAgentProposal", "Read back uncertain proposal items", "Agent control", statuses,
		func(ctx context.Context, in *WorkbenchAgentProposalPath) (common.WorkbenchAgentControlResult, error) {
			return s.ReconcileWorkbenchAgentProposal(ctx, in.Delegation, in.Proposal)
		})
	registerWorkbenchContext(api, http.MethodPost, proposal+"/recovery", "recoverWorkbenchAgentItem", "Draft a recovery proposal for a verified item", "Agent control", statuses,
		func(ctx context.Context, in *workbenchAgentRecoveryInput) (common.WorkbenchAgentControlResult, error) {
			return s.RecoverWorkbenchAgentItem(ctx, in.Delegation, in.Proposal, in.Body.RequestID, in.Body.RecoveryID)
		})
}
