package services

import "github.com/alswl/apilot/core/pkg/common"

func (s *Service) PauseWorkbench(id string, version int64, paused bool) (common.WorkbenchSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopping {
		return common.WorkbenchSnapshot{}, common.Err("CONFLICT", "App is stopping")
	}
	store, err := s.workbenchStore()
	if err != nil {
		return common.WorkbenchSnapshot{}, err
	}
	snapshot, err := s.WorkbenchSnapshot(id)
	if err != nil {
		return snapshot, err
	}
	if snapshot.ParentConnectionID == "" && !s.workbenchPlugins[snapshot.Kind].capabilities.Refresh {
		return snapshot, common.Err("INVALID_ARGUMENT", "Local does not run scheduled scans")
	}
	if snapshot.Version != version {
		return snapshot, common.Err("STALE_REVISION", "Connection configuration changed")
	}
	if !paused && snapshot.PluginDisabled {
		return snapshot, common.Err("CONFLICT", "Connector plugin is disabled")
	}
	if snapshot.Paused == paused {
		return snapshot, nil
	}
	if snapshot.ParentConnectionID != "" {
		connectorStore, err := s.managedConnectorStore()
		if err != nil {
			return snapshot, err
		}
		if err := connectorStore.PauseWorkbenchConnectorScope(id, version, paused); err != nil {
			return snapshot, err
		}
		if cancel := s.workbenchActive[id]; cancel != nil {
			cancel()
		} else if !paused {
			_, _ = s.startWorkbenchConnectorRunLocked(connectorStore, id, "resume", false)
		}
		s.volatileRevision.Add(1)
		return s.WorkbenchSnapshot(id)
	}
	connection := snapshot.WorkbenchConnection
	connection.Paused = paused
	connection.Version++
	if err := store.SaveWorkbench(connection, false); err != nil {
		return snapshot, err
	}
	if cancel := s.workbenchActive[id]; cancel != nil {
		cancel()
	} else if !paused {
		if err := s.startWorkbenchLocked(store, id, "resume"); err != nil {
			return snapshot, err
		}
	}
	return s.WorkbenchSnapshot(id)
}

func (s *Service) CancelWorkbenchSync(id string, attemptID int64) (common.WorkbenchSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot, err := s.WorkbenchSnapshot(id)
	if err != nil {
		return snapshot, err
	}
	if snapshot.ParentConnectionID != "" {
		store, err := s.managedConnectorStore()
		if err != nil {
			return snapshot, err
		}
		run, err := store.WorkbenchConnectorLastRun(id)
		if err != nil {
			return snapshot, err
		}
		appendConnectorAttempt(&snapshot, run)
		if run != nil && run.LegacyID == attemptID {
			if run.Status == "cancelled" {
				return snapshot, nil
			}
			if cancel := s.workbenchActive[id]; run.Status == "running" && cancel != nil {
				cancel()
				return snapshot, nil
			}
		}
		return snapshot, common.Err("CONFLICT", "Sync attempt is no longer active")
	}
	for i, attempt := range snapshot.Attempts {
		if attempt.ID != attemptID {
			continue
		}
		if attempt.State == "cancelled" {
			return snapshot, nil
		}
		if i == 0 && attempt.State == "running" {
			if cancel := s.workbenchActive[id]; cancel != nil {
				cancel()
				return snapshot, nil
			}
		}
		break
	}
	return snapshot, common.Err("CONFLICT", "Sync attempt is no longer active")
}

func (s *Service) WorkbenchSyncDetails(id string) (common.WorkbenchSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot, err := s.WorkbenchSnapshot(id)
	if err != nil {
		return snapshot, err
	}
	if snapshot.ParentConnectionID != "" {
		store, err := s.managedConnectorStore()
		if err != nil {
			return snapshot, err
		}
		run, err := store.WorkbenchConnectorLastRun(id)
		if err != nil {
			return snapshot, err
		}
		appendConnectorAttempt(&snapshot, run)
		if snapshot.AccessState != "available" {
			return snapshot, nil
		}
	}
	if store, ok := s.store.(interface {
		WorkbenchPendingWrites(string) ([]common.WorkbenchTaskReceipt, error)
	}); ok {
		receipts, err := store.WorkbenchPendingWrites(id)
		if err != nil {
			return snapshot, err
		}
		for _, receipt := range receipts {
			if snapshot.ParentConnectionID != "" {
				operations, ok := s.store.(workbenchTaskOperationStore)
				if !ok {
					return snapshot, common.Err("INTERNAL", "Task operation storage unavailable")
				}
				op, err := operations.WorkbenchTaskOperation(receipt.RequestID)
				if err != nil {
					if common.ProtocolError(err).Code == "NOT_FOUND" {
						continue
					}
					return snapshot, err
				}
				pending, err := s.workbenchOperationVisibility(snapshot, op)
				if err != nil {
					if common.ProtocolError(err).Code == "NOT_FOUND" {
						continue
					}
					return snapshot, err
				}
				receipt = op.Receipt
				if pending {
					snapshot.PendingWrites = append(snapshot.PendingWrites, restrictedConnectorReceipt(receipt))
					continue
				}
			}
			if receipt.SyncState == common.WorkbenchOperationNeedsReview && s.operationRunning[receipt.RequestID] {
				receipt.SyncState = common.WorkbenchOperationDispatching
			}
			snapshot.PendingWrites = append(snapshot.PendingWrites, receipt)
		}
	}
	return snapshot, nil
}

func appendConnectorAttempt(snapshot *common.WorkbenchSnapshot, run *common.WorkbenchSyncRun) {
	if run == nil {
		return
	}
	snapshot.Attempts = []common.WorkbenchAttempt{{ID: run.LegacyID, Started: run.StartedAt, Finished: run.FinishedAt, Trigger: run.Trigger,
		State: run.Status, SyncType: run.Mode, RequestCount: run.Requests, PageCount: run.Pages, Error: run.ErrorKind}}
}
