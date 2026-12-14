package services

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
)

const (
	agentReview         = "review"
	agentGranted        = "granted"
	agentSent           = "submitted"
	agentCancelled      = "cancelled"
	agentApprovalWindow = 5 * time.Minute
	agentMaxItems       = 16
)

type workbenchAgentControlStore interface {
	SaveWorkbenchAgentControl(common.WorkbenchAgentControlDelegation) error
	WorkbenchAgentControl(string) (common.WorkbenchAgentControlDelegation, error)
	WorkbenchAgentControlIDs() ([]string, error)
}

// WorkbenchAgentAccess is scoped to a host-created delegation. Pass this capability,
// rather than the Service or its human HTTP client, to an agent runtime.
type WorkbenchAgentAccess struct {
	host       *Service
	delegation string
}

func (s *Service) CreateWorkbenchAgentDelegation(objects []string) (string, error) {
	if len(objects) == 0 || len(objects) > agentMaxItems {
		return "", common.Err("INVALID_ARGUMENT", "Select one to sixteen authorized tasks")
	}
	objects = slices.Clone(objects)
	slices.Sort(objects)
	objects = slices.Compact(objects)
	for _, object := range objects {
		if object == "" {
			return "", common.Err("INVALID_ARGUMENT", "Task ID is required")
		}
		task, err := s.WorkbenchTask(object)
		if err != nil {
			return "", err
		}
		if task.SourceVerificationPending {
			return "", common.Err("FORBIDDEN", "Task access is unverified")
		}
	}
	d := common.WorkbenchAgentControlDelegation{ID: common.ID(), Objects: objects}
	db, err := s.agentControlStore()
	if err != nil {
		return "", err
	}
	if err := db.SaveWorkbenchAgentControl(d); err != nil {
		return "", err
	}
	return d.ID, nil
}

func (s *Service) WorkbenchAgentAccess(id string) (WorkbenchAgentAccess, error) {
	db, err := s.agentControlStore()
	if err != nil {
		return WorkbenchAgentAccess{}, err
	}
	if _, err := db.WorkbenchAgentControl(id); err != nil {
		return WorkbenchAgentAccess{}, err
	}
	return WorkbenchAgentAccess{host: s, delegation: id}, nil
}

func (a WorkbenchAgentAccess) ReadTask(id string) (common.WorkbenchAgentTaskFacts, error) {
	var empty common.WorkbenchAgentTaskFacts
	if a.host == nil {
		return empty, common.Err("FORBIDDEN", "Host delegation is required")
	}
	db, err := a.host.agentControlStore()
	if err != nil {
		return empty, err
	}
	d, err := db.WorkbenchAgentControl(a.delegation)
	if err != nil {
		return empty, err
	}
	if !slices.Contains(d.Objects, id) {
		return empty, common.Err("FORBIDDEN", "Task is outside the delegation")
	}
	task, err := a.host.WorkbenchTask(id)
	if err != nil {
		return empty, err
	}
	c, err := a.host.WorkbenchSnapshot(task.ConnectionID)
	if err != nil {
		return empty, err
	}
	if task.SourceVerificationPending || c.Paused || c.PluginDisabled || !c.Capabilities.Read {
		return empty, common.Err("FORBIDDEN", "Task read is unavailable")
	}
	if c.ParentConnectionID != "" {
		if _, _, err := a.host.readableConnectorScope(c.ID); err != nil {
			return empty, common.Err("FORBIDDEN", "Connector read permission is unavailable")
		}
	}
	return common.WorkbenchAgentTaskFacts{ObjectID: task.ID, ConnectionID: task.ConnectionID, State: task.State}, nil
}

func (a WorkbenchAgentAccess) Propose(ctx context.Context, id string, actions []common.WorkbenchAgentStateAction) (common.WorkbenchAgentControlResult, error) {
	if a.host == nil {
		return common.WorkbenchAgentControlResult{}, common.Err("FORBIDDEN", "Host delegation is required")
	}
	return a.host.proposeWorkbenchAgentControl(ctx, a.delegation, id, actions, "", false, "", nil)
}

func (s *Service) agentControlStore() (workbenchAgentControlStore, error) {
	store, ok := s.store.(workbenchAgentControlStore)
	if !ok {
		return nil, common.Err("INTERNAL", "Agent control storage unavailable")
	}
	return store, nil
}

func (s *Service) agentControlItem(ctx context.Context, d common.WorkbenchAgentControlDelegation, action common.WorkbenchAgentStateAction) (common.WorkbenchAgentControlItem, error) {
	var empty common.WorkbenchAgentControlItem
	if action.State != "open" && action.State != "done" {
		return empty, common.Err("INVALID_ARGUMENT", "Use an explicit open or done state")
	}
	if !slices.Contains(d.Objects, action.ObjectID) {
		return empty, common.Err("FORBIDDEN", "Task is outside the delegation")
	}
	task, err := s.WorkbenchTask(action.ObjectID)
	if err != nil {
		return empty, err
	}
	c, err := s.WorkbenchSnapshot(task.ConnectionID)
	if err != nil {
		return empty, err
	}
	obsidian := c.ParentConnectionID == "" && c.Kind == common.WorkbenchObsidianTasks
	connector := c.ParentConnectionID != "" && c.Kind == "github-issues"
	if (!obsidian && !connector) || c.Paused || c.PluginDisabled || !c.WriteEnabled || c.WriteDenied ||
		!c.Capabilities.SetState || task.TargetVersion == "" || c.Version != task.ConnectionVersion {
		return empty, common.Err("FORBIDDEN", "Source write permission or capability is unavailable")
	}
	if (task.State != "open" && task.State != "done") || task.State == action.State {
		return empty, common.Err("CONFLICT", "Task must have the opposite known state")
	}
	item := common.WorkbenchAgentControlItem{Action: action, ConnectionID: c.ID, ConnectionVersion: c.Version,
		SourceKind: c.Kind, Before: task.State, TargetVersion: task.TargetVersion, Reversible: obsidian}
	if obsidian {
		store, err := s.workbenchStore()
		if err != nil {
			return empty, err
		}
		raw, err := store.WorkbenchObject(task.ID)
		if err != nil {
			return empty, err
		}
		_, _, _, conflict, err := prepareWorkbenchObsidianState(ctx, c, agentControlWrite(item), raw)
		if err != nil || conflict.SyncState != "" {
			return empty, common.Err("STALE_REVISION", "Source task changed or could not be verified")
		}
	} else {
		scope, process, err := s.readableConnectorScope(c.ID)
		if err != nil {
			return empty, err
		}
		registered := s.registeredConnector(scope.ConnectorID)
		if registered == nil || registered.process != process {
			return empty, common.Err("FORBIDDEN", "Connector identity is unverified")
		}
		item.MappingRevision = scope.MappingRevision
		item.AuthorizationVersion = workbenchFingerprint([]any{scope.Context, scope.AuthGeneration, scope.ConfigRevision, registered.release.PackageDigest})
		meta, err := s.workbenchEditMetadata(ctx, task.ID, c.ID, false)
		stateAction := "close"
		if action.State == "open" {
			stateAction = "reopen"
		}
		if err != nil || meta.Observation == nil || meta.Observation.Version == "" ||
			meta.Observation.Version != task.NativeFields["source_version"] ||
			!connectorActionValid(meta.EditMetadataResult, stateAction, nil) {
			return empty, common.Err("FORBIDDEN", "Connector action or source version is unverified")
		}
	}
	return item, nil
}

func agentControlWrite(item common.WorkbenchAgentControlItem) common.WorkbenchTaskWrite {
	input := common.WorkbenchTaskWrite{RequestID: item.RequestID, ConnectionID: item.ConnectionID,
		ConnectionVersion: item.ConnectionVersion, SourceObjectID: item.Action.ObjectID,
		TargetVersion: item.TargetVersion, State: item.Action.State}
	if item.AuthorizationVersion != "" {
		input.MappingRevision = &item.MappingRevision
	}
	return input
}

// Keep authorization changes distinct from completion progress. A grant and
// the submitted operation it becomes represent the same cumulative scope.
func agentControlReviewScope(d common.WorkbenchAgentControlDelegation, id string, ownItems int) (int, string) {
	type scopeEntry struct {
		ID       string
		Revision int
		Granted  bool
	}
	entries := make([]scopeEntry, 0, len(d.Proposals))
	for _, p := range d.Proposals {
		if p.ID != id && p.Status != agentCancelled {
			ownItems += len(p.Items)
			entries = append(entries, scopeEntry{p.ID, p.Revision, p.Decision == "host_confirmed" || p.Decision == "low_impact_policy"})
		}
	}
	return ownItems, workbenchFingerprint(entries)
}

func agentControlReviewStale(d common.WorkbenchAgentControlDelegation, p common.WorkbenchAgentControlProposal) bool {
	count, scope := agentControlReviewScope(d, p.ID, len(p.Items))
	return p.Status == agentReview && (p.CumulativeWrites != count || p.ReviewScope != scope)
}

type agentControlIntentBoundary struct {
	connectionID      string
	targetVersion     string
	connectionVersion int64
	audit             *common.WorkbenchIntentAudit
}

func (s *Service) proposeWorkbenchAgentControl(ctx context.Context, delegation, id string, actions []common.WorkbenchAgentStateAction, replaceDigest string, forceReview bool, reason string, intent *agentControlIntentBoundary) (common.WorkbenchAgentControlResult, error) {
	var empty common.WorkbenchAgentControlResult
	if id == "" || len(id) > 128 || len(actions) == 0 || len(actions) > agentMaxItems {
		return empty, common.Err("INVALID_ARGUMENT", "Provide a proposal ID and one to sixteen actions")
	}
	s.agentControlMu.Lock()
	defer s.agentControlMu.Unlock()
	db, err := s.agentControlStore()
	if err != nil {
		return empty, err
	}
	d, err := db.WorkbenchAgentControl(delegation)
	if err != nil {
		return empty, err
	}
	index := findAgentControlProposal(d, id)
	cumulative, scope := agentControlReviewScope(d, id, len(actions))
	revision := 1
	if index >= 0 {
		p := d.Proposals[index]
		oldActions := make([]common.WorkbenchAgentStateAction, len(p.Items))
		for i, item := range p.Items {
			oldActions[i] = item.Action
		}
		if replaceDigest == "" && slices.Equal(actions, oldActions) {
			return s.agentControlResult(p)
		}
		if replaceDigest == "" || p.Status != agentReview || p.Digest != replaceDigest {
			return empty, common.Err("CONFLICT", "Proposal changed or is no longer reviewable")
		}
		for _, action := range actions {
			if !slices.Contains(oldActions, action) {
				return empty, common.Err("INVALID_ARGUMENT", "A revision may only retain existing actions")
			}
		}
		revision = p.Revision + 1
		forceReview = true
	} else if replaceDigest != "" {
		return empty, common.Err("NOT_FOUND", "Proposal not found")
	}
	p := common.WorkbenchAgentControlProposal{ID: id, Revision: revision, Status: agentReview, Impact: "high",
		CumulativeWrites: cumulative, ReviewScope: scope, ExpiresAt: time.Now().UTC().Add(agentApprovalWindow), Reason: reason}
	if index >= 0 {
		p.IntentAudit = d.Proposals[index].IntentAudit
	}
	if intent != nil {
		p.IntentAudit = intent.audit
	}
	seen := map[string]bool{}
	for i, action := range actions {
		if seen[action.ObjectID] {
			return empty, common.Err("INVALID_ARGUMENT", "Each object may appear only once per proposal")
		}
		seen[action.ObjectID] = true
		item, err := s.agentControlItem(ctx, d, action)
		if err != nil {
			return empty, err
		}
		if intent != nil && (item.ConnectionID != intent.connectionID || item.TargetVersion != intent.targetVersion || item.ConnectionVersion != intent.connectionVersion) {
			return empty, common.Err("STALE_REVISION", "Task changed after intent inference")
		}
		item.RequestID = "agent-" + workbenchFingerprint([]any{delegation, id, revision, i})
		p.Items = append(p.Items, item)
	}
	p.Digest = workbenchFingerprint(p)
	if !forceReview && cumulative == 1 && p.Items[0].Reversible {
		p.Impact = "low"
		p.Digest = ""
		p.Digest = workbenchFingerprint(p)
		p.Status, p.Decision = agentGranted, "low_impact_policy"
		now := time.Now().UTC()
		p.DecidedAt = &now
	}
	if index < 0 {
		index = len(d.Proposals)
		d.Proposals = append(d.Proposals, p)
	} else {
		d.History = append(d.History, d.Proposals[index])
		d.Proposals[index] = p
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if err := db.SaveWorkbenchAgentControl(d); err != nil {
		return empty, err
	}
	if p.Status == agentGranted {
		if err := s.dispatchWorkbenchAgentControl(ctx, db, &d, index); err != nil {
			return empty, err
		}
	}
	return s.agentControlResult(d.Proposals[index])
}

func agentControlMissing(err error) bool {
	problem, ok := errors.AsType[*common.Error](err)
	return ok && problem.Code == "NOT_FOUND"
}

func (s *Service) dispatchWorkbenchAgentControl(ctx context.Context, db workbenchAgentControlStore, d *common.WorkbenchAgentControlDelegation, index int) error {
	p := &d.Proposals[index]
	ops, ok := s.store.(workbenchTaskOperationStore)
	if !ok {
		return common.Err("INTERNAL", "Task operation storage unavailable")
	}
	for i := range p.Items {
		if i > 0 && p.Items[i-1].Failure == "" {
			if err := s.waitWorkbenchAgentDispatch(ctx, ops, p.Items[i-1].RequestID); err != nil {
				return err
			}
		}
		item := &p.Items[i]
		if item.Failure != "" {
			continue
		}
		_, err := ops.WorkbenchTaskOperation(item.RequestID)
		if err == nil {
			continue
		}
		if !agentControlMissing(err) {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !time.Now().Before(p.ExpiresAt) {
			if i == 0 {
				d.History = append(d.History, *p)
				p.Status, p.Reason = agentReview, "Authorization expired before dispatch. Revise and review the proposal."
				p.Decision, p.DecidedAt = "", nil
				return db.SaveWorkbenchAgentControl(*d)
			}
			item.Failure = "Authorization expired before dispatch"
			if err := db.SaveWorkbenchAgentControl(*d); err != nil {
				return err
			}
			continue
		}
		current, err := s.agentControlItem(ctx, *d, item.Action)
		if err != nil || current.TargetVersion != item.TargetVersion || current.ConnectionVersion != item.ConnectionVersion ||
			current.ConnectionID != item.ConnectionID || current.SourceKind != item.SourceKind ||
			current.AuthorizationVersion != item.AuthorizationVersion || current.MappingRevision != item.MappingRevision {
			// Before any item reaches the source, the whole proposal can be revised.
			if i == 0 {
				d.History = append(d.History, *p)
				p.Status, p.Reason = agentReview, "Source or permission changed. Revise the proposal before approval."
				p.Decision, p.DecidedAt = "", nil
				p.ExpiresAt = time.Time{}
				return db.SaveWorkbenchAgentControl(*d)
			}
			item.Failure = "Source or permission changed before dispatch"
			if err := db.SaveWorkbenchAgentControl(*d); err != nil {
				return err
			}
			continue
		}
		_, err = s.SubmitWorkbenchTaskOperation(agentControlWrite(*item))
		if err == nil {
			continue
		}
		_, lookup := ops.WorkbenchTaskOperation(item.RequestID)
		if lookup == nil {
			continue
		}
		if !agentControlMissing(lookup) {
			return lookup
		}
		problem, ok := errors.AsType[*common.Error](err)
		if !ok || problem.Code == "INTERNAL" || s.ctx.Err() != nil {
			return err
		}
		item.Failure = problem.Code
		if err := db.SaveWorkbenchAgentControl(*d); err != nil {
			return err
		}
	}
	p.Status = agentSent
	return db.SaveWorkbenchAgentControl(*d)
}

// Serialize admissions in a batch so each Connector item observes the snapshot
// fence left by the preceding write. An uncertain receipt is safe to move past.
func (s *Service) waitWorkbenchAgentDispatch(ctx context.Context, ops workbenchTaskOperationStore, id string) error {
	timer := time.NewTicker(15 * time.Millisecond)
	defer timer.Stop()
	for {
		op, err := ops.WorkbenchTaskOperation(id)
		if err != nil {
			return err
		}
		if op.Phase != common.WorkbenchOperationAccepted && op.Phase != common.WorkbenchOperationDispatching {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.ctx.Done():
			return s.ctx.Err()
		case <-timer.C:
		}
	}
}

func (s *Service) agentControlResult(p common.WorkbenchAgentControlProposal) (common.WorkbenchAgentControlResult, error) {
	result := common.WorkbenchAgentControlResult{Proposal: p, Outcomes: make([]common.WorkbenchAgentControlOutcome, 0, len(p.Items))}
	for _, item := range p.Items {
		out := common.WorkbenchAgentControlOutcome{RequestID: item.RequestID, Status: "not_started"}
		if item.Failure != "" {
			out.Status = "failed"
		} else if p.Status == agentSent || p.Status == agentGranted {
			receipt, err := s.WorkbenchTaskOperationReceipt(item.RequestID)
			if err != nil && !agentControlMissing(err) {
				return result, err
			}
			out.Phase = receipt.SyncState
			switch receipt.SyncState {
			case common.WorkbenchOperationConfirmed:
				out.Status = "succeeded"
			case common.WorkbenchOperationNotExecuted, common.WorkbenchOperationConflict:
				out.Status = "failed"
			default:
				out.Status = "pending_verification"
			}
		}
		result.Outcomes = append(result.Outcomes, out)
	}
	return result, nil
}

func findAgentControlProposal(d common.WorkbenchAgentControlDelegation, id string) int {
	return slices.IndexFunc(d.Proposals, func(p common.WorkbenchAgentControlProposal) bool { return p.ID == id })
}

func (s *Service) WorkbenchAgentProposal(delegation, id string) (common.WorkbenchAgentControlResult, error) {
	db, err := s.agentControlStore()
	if err != nil {
		return common.WorkbenchAgentControlResult{}, err
	}
	d, err := db.WorkbenchAgentControl(delegation)
	if err != nil {
		return common.WorkbenchAgentControlResult{}, err
	}
	i := findAgentControlProposal(d, id)
	if i < 0 {
		return common.WorkbenchAgentControlResult{}, common.Err("NOT_FOUND", "Proposal not found")
	}
	p := d.Proposals[i]
	p.ReviewStale = agentControlReviewStale(d, p)
	return s.agentControlResult(p)
}

// DecideWorkbenchAgentProposal belongs to the trusted host surface, never WorkbenchAgentAccess.
func (s *Service) DecideWorkbenchAgentProposal(ctx context.Context, delegation, id, digest string, approve bool) (common.WorkbenchAgentControlResult, error) {
	var empty common.WorkbenchAgentControlResult
	s.agentControlMu.Lock()
	defer s.agentControlMu.Unlock()
	db, err := s.agentControlStore()
	if err != nil {
		return empty, err
	}
	d, err := db.WorkbenchAgentControl(delegation)
	if err != nil {
		return empty, err
	}
	i := findAgentControlProposal(d, id)
	if i < 0 {
		return empty, common.Err("NOT_FOUND", "Proposal not found")
	}
	p := &d.Proposals[i]
	if digest == "" || p.Digest != digest {
		return empty, common.Err("CONFLICT", "Proposal digest changed")
	}
	if (!approve && p.Status == agentCancelled) || (approve && (p.Status == agentSent || p.Status == agentGranted) && p.Decision == "host_confirmed") {
		return s.agentControlResult(*p)
	}
	if p.Status != agentReview {
		return empty, common.Err("CONFLICT", "Proposal is no longer reviewable")
	}
	if approve && agentControlReviewStale(d, *p) {
		return empty, common.Err("STALE_REVISION", "Delegation scope changed. Use the proposal revision endpoint, then confirm the new digest.")
	}
	now := time.Now().UTC()
	if approve && !now.Before(p.ExpiresAt) {
		return empty, common.Err("STALE_REVISION", "Proposal review expired")
	}
	p.DecidedAt = &now
	p.Status, p.Decision = agentCancelled, "host_cancelled"
	if approve {
		p.Status, p.Decision = agentGranted, "host_confirmed"
	}
	if err := db.SaveWorkbenchAgentControl(d); err != nil {
		return empty, err
	}
	if approve {
		if err := s.dispatchWorkbenchAgentControl(ctx, db, &d, i); err != nil {
			return empty, err
		}
	}
	return s.agentControlResult(*p)
}

func (s *Service) ReviseWorkbenchAgentProposal(ctx context.Context, delegation, id, digest string, actions []common.WorkbenchAgentStateAction) (common.WorkbenchAgentControlResult, error) {
	if digest == "" {
		return common.WorkbenchAgentControlResult{}, common.Err("INVALID_ARGUMENT", "Proposal digest is required")
	}
	return s.proposeWorkbenchAgentControl(ctx, delegation, id, actions, digest, true, "Revised scope or source baseline", nil)
}

func (s *Service) ReconcileWorkbenchAgentProposal(ctx context.Context, delegation, id string) (common.WorkbenchAgentControlResult, error) {
	result, err := s.WorkbenchAgentProposal(delegation, id)
	if err != nil {
		return result, err
	}
	for _, out := range result.Outcomes {
		if out.Phase == common.WorkbenchOperationNeedsReview {
			_, _ = s.ReconcileWorkbenchTaskOperation(ctx, out.RequestID)
		}
	}
	return s.WorkbenchAgentProposal(delegation, id)
}

func (s *Service) RecoverWorkbenchAgentItem(ctx context.Context, delegation, id, requestID, recoveryID string) (common.WorkbenchAgentControlResult, error) {
	var empty common.WorkbenchAgentControlResult
	prior, err := s.WorkbenchAgentProposal(delegation, id)
	if err != nil {
		return empty, err
	}
	i := slices.IndexFunc(prior.Proposal.Items, func(item common.WorkbenchAgentControlItem) bool { return item.RequestID == requestID })
	if i < 0 || !prior.Proposal.Items[i].Reversible || prior.Outcomes[i].Status != "succeeded" {
		return empty, common.Err("CONFLICT", "No verified reversible result for this item")
	}
	item := prior.Proposal.Items[i]
	receipt, err := s.WorkbenchTaskOperationReceipt(requestID)
	if err != nil {
		return empty, err
	}
	task, err := s.WorkbenchTask(item.Action.ObjectID)
	if err != nil {
		return empty, err
	}
	if receipt.VerifiedTargetVersion == "" || task.ConnectionID != item.ConnectionID {
		return empty, common.Err("CONFLICT", "Verified source baseline is unavailable")
	}
	reason := "Restore the previously verified task state"
	if receipt.VerifiedTargetVersion != task.TargetVersion || task.ConnectionVersion != item.ConnectionVersion {
		reason = "Source changed since the verified write (verified version " + receipt.VerifiedTargetVersion + ", current version " + task.TargetVersion + "); review current and proposed state"
	}
	if task.State != item.Action.State {
		return empty, common.Err("STALE_REVISION", "Source state changed from "+item.Action.State+" to "+task.State+"; review current source")
	}
	return s.proposeWorkbenchAgentControl(ctx, delegation, recoveryID,
		[]common.WorkbenchAgentStateAction{{ObjectID: task.ID, State: item.Before}}, "", true, reason, nil)
}

func (s *Service) resumeWorkbenchAgentControl() {
	defer s.wg.Done()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		s.resumeGrantedWorkbenchAgentProposals()
		select {
		case <-s.ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Service) resumeGrantedWorkbenchAgentProposals() {
	db, err := s.agentControlStore()
	if err != nil {
		return
	}
	ids, err := db.WorkbenchAgentControlIDs()
	if err != nil {
		return
	}
	for _, id := range ids {
		if s.ctx.Err() != nil {
			return
		}
		s.agentControlMu.Lock()
		d, err := db.WorkbenchAgentControl(id)
		if err == nil {
			for i, p := range d.Proposals {
				if p.Status == agentGranted {
					ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
					_ = s.dispatchWorkbenchAgentControl(ctx, db, &d, i)
					cancel()
				}
			}
		}
		s.agentControlMu.Unlock()
	}
}
