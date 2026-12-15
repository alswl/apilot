package dal

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
)

const conversationRequestFields = "request_id,revision,status,code,CASE WHEN status='running' THEN lease_until ELSE 0 END"

func scanConversationRequest(row conversationRow) (r common.WorkbenchConversationRequest, err error) {
	err = row.Scan(&r.ID, &r.Revision, &r.Status, &r.Code, &r.LeaseUntil)
	return r, conversationNotFound(err)
}

func conversationExists(ctx context.Context, tx *sql.Tx, scope common.WorkbenchConversationScope, id string) error {
	var exists int
	err := tx.QueryRowContext(ctx, "SELECT 1 FROM workbench_assistant_conversations WHERE id=? AND "+conversationScope, append([]any{id}, conversationArgs(scope)...)...).Scan(&exists)
	return conversationNotFound(err)
}

func (s *Store) WorkbenchConversationRequest(ctx context.Context, scope common.WorkbenchConversationScope, id, request, client string, revision int64) (common.WorkbenchConversationRequest, error) {
	r, err := scanConversationRequest(s.db.QueryRowContext(ctx, "SELECT "+conversationRequestFields+`
		FROM workbench_assistant_requests WHERE conversation_id=? AND request_id=? AND client_id=? AND revision=?
		AND EXISTS (SELECT 1 FROM workbench_assistant_conversations WHERE id=conversation_id AND `+conversationScope+")",
		append([]any{id, request, client, revision}, conversationArgs(scope)...)...))
	if err == nil && r.Status == "running" && r.LeaseUntil <= time.Now().UnixMilli() {
		r.Status, r.Code, r.LeaseUntil = "interrupted", "lease_expired", 0
	}
	return r, err
}

func (s *Store) AdmitWorkbenchConversationRequest(ctx context.Context, scope common.WorkbenchConversationScope, id string, in common.WorkbenchConversationSend, now, lease int64) (common.WorkbenchConversationRequest, bool, error) {
	var empty common.WorkbenchConversationRequest
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return empty, false, err
	}
	defer tx.Rollback()
	if err := conversationExists(ctx, tx, scope, id); err != nil {
		return empty, false, err
	}
	var owner string
	err = tx.QueryRowContext(ctx, "SELECT client_id FROM workbench_assistant_requests WHERE conversation_id=? AND request_id=?", id, in.RequestID).Scan(&owner)
	switch {
	case err == nil:
		if owner != in.ClientID {
			return empty, false, common.Err("CONFLICT", "Request identity is already in use")
		}
		previous, err := scanConversationRequest(tx.QueryRowContext(ctx, "SELECT "+conversationRequestFields+" FROM workbench_assistant_requests WHERE conversation_id=? AND request_id=?", id, in.RequestID))
		if err == nil && previous.Revision != in.ExpectedRevision+1 {
			return empty, false, common.Err("CONFLICT", "Request identity is already in use")
		}
		return previous, false, err
	case !errors.Is(err, sql.ErrNoRows):
		return empty, false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE workbench_assistant_requests SET status='interrupted',code='lease_expired'
		WHERE conversation_id=? AND status='running' AND lease_until<=?`, id, now); err != nil {
		return empty, false, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE workbench_assistant_conversations SET revision=revision+1
		WHERE id=? AND revision=? AND NOT EXISTS (
			SELECT 1 FROM workbench_assistant_requests WHERE conversation_id=? AND status='running')`, id, in.ExpectedRevision, id)
	if err != nil {
		return empty, false, err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		if err != nil {
			return empty, false, err
		}
		return empty, false, common.Err("CONFLICT", "Conversation changed or already has an active reply")
	}
	r := common.WorkbenchConversationRequest{ID: in.RequestID, Revision: in.ExpectedRevision + 1, Status: "running", LeaseUntil: lease}
	if _, err = tx.ExecContext(ctx, `INSERT INTO workbench_assistant_requests(conversation_id,request_id,client_id,revision,status,lease_until)
		VALUES(?,?,?,?,'running',?)`, id, r.ID, in.ClientID, r.Revision, lease); err != nil {
		return empty, false, err
	}
	// Older request receipts can expire. The monotonic revision still prevents
	// a delayed send with an evicted ID from being admitted again.
	if _, err = tx.ExecContext(ctx, "DELETE FROM workbench_assistant_requests WHERE conversation_id=? AND revision<=?", id, r.Revision-32); err != nil {
		return empty, false, err
	}
	return r, true, tx.Commit()
}

func (s *Store) RenewWorkbenchConversationRequest(ctx context.Context, scope common.WorkbenchConversationScope, id, request, client string, revision, now, lease int64) error {
	result, err := s.db.ExecContext(ctx, `UPDATE workbench_assistant_requests SET lease_until=?
		WHERE conversation_id=? AND request_id=? AND client_id=? AND revision=? AND status='running' AND lease_until>?
		AND EXISTS (SELECT 1 FROM workbench_assistant_conversations WHERE id=conversation_id AND `+conversationScope+")",
		append([]any{lease, id, request, client, revision, now}, conversationArgs(scope)...)...)
	return conversationRequestChanged(result, err)
}

func conversationRequestChanged(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return common.Err("NOT_FOUND", "Active conversation request not found")
	}
	return nil
}

func (s *Store) CancelWorkbenchConversationRequest(ctx context.Context, scope common.WorkbenchConversationScope, id, request, client string, revision int64) (bool, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE workbench_assistant_requests SET status='cancelled',code='cancelled'
		WHERE conversation_id=? AND request_id=? AND client_id=? AND revision=? AND status='running' AND lease_until>?
		AND EXISTS (SELECT 1 FROM workbench_assistant_conversations WHERE id=conversation_id AND `+conversationScope+")",
		append([]any{id, request, client, revision, time.Now().UnixMilli()}, conversationArgs(scope)...)...)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func (s *Store) FinishWorkbenchConversationRequest(ctx context.Context, scope common.WorkbenchConversationScope, id string, r common.WorkbenchConversationRequest, now int64, question, reply string, title bool) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	success := r.Status == "succeeded"
	if success {
		if err := conversationExists(ctx, tx, scope, id); err != nil {
			if common.ProtocolError(err).Code != "NOT_FOUND" {
				return false, err
			}
			success, r.Status, r.Code = false, "interrupted", "context_unavailable"
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE workbench_assistant_requests
		SET status=CASE WHEN lease_until<=? THEN 'interrupted' ELSE ? END,
		    code=CASE WHEN lease_until<=? THEN 'lease_expired' ELSE ? END
		WHERE conversation_id=? AND request_id=? AND revision=? AND status='running'`,
		now, r.Status, now, r.Code, id, r.ID, r.Revision)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	if !success {
		return false, tx.Commit()
	}
	var applied bool
	if err := tx.QueryRowContext(ctx, `SELECT status='succeeded' FROM workbench_assistant_requests
		WHERE conversation_id=? AND request_id=?`, id, r.ID).Scan(&applied); err != nil || !applied {
		if err != nil {
			return false, err
		}
		return false, tx.Commit()
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO workbench_assistant_turns VALUES(?,?,?,?)", id, r.Revision, question, reply); err != nil {
		return false, err
	}
	state := "done"
	if title {
		state = "claimed"
	}
	result, err = tx.ExecContext(ctx, `UPDATE workbench_assistant_conversations SET title_state=? WHERE id=? AND title_state='unattempted'`, state, id)
	if err != nil {
		return false, err
	}
	claimed, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE workbench_assistant_conversations SET updated_at=? WHERE id=?", now, id); err != nil {
		return false, err
	}
	return title && claimed == 1, tx.Commit()
}

func (s *Store) FinishWorkbenchConversationTitle(ctx context.Context, id, title string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE workbench_assistant_conversations SET title=?,title_state='done' WHERE id=? AND title_state='claimed'", title, id)
	return err
}

func (s *Store) RecoverWorkbenchConversationRequests() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("UPDATE workbench_assistant_requests SET status='interrupted',code='host_restarted' WHERE status='running'"); err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE workbench_assistant_conversations SET title_state='done' WHERE title_state='claimed'"); err != nil {
		return err
	}
	return tx.Commit()
}
