package dal

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/alswl/apilot/core/pkg/common"
)

const conversationFields = "id,context,task_id,revision,title,title_state='claimed',updated_at"
const conversationScope = `context=? AND task_id=? AND connection_id=? AND source_kind=? AND
	(context='workbench' OR EXISTS (
		SELECT 1 FROM workbench_objects WHERE id=task_id AND connection_id=workbench_assistant_conversations.connection_id
		AND json_extract(payload,'$.kind')=workbench_assistant_conversations.source_kind AND verification_pending=0 AND ` + workbenchObjectVisible + `))`

type conversationRow interface{ Scan(...any) error }

func conversationArgs(scope common.WorkbenchConversationScope) []any {
	return []any{scope.Context, scope.TaskID, scope.ConnectionID, scope.SourceKind}
}

func conversationNotFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return common.Err("NOT_FOUND", "Conversation or request not found")
	}
	return err
}

func scanConversation(row conversationRow) (c common.WorkbenchConversation, err error) {
	err = row.Scan(&c.ID, &c.Context, &c.TaskID, &c.Revision, &c.Title, &c.TitlePending, &c.UpdatedAt)
	return c, conversationNotFound(err)
}

func (s *Store) CreateWorkbenchConversation(ctx context.Context, scope common.WorkbenchConversationScope, now int64) (common.WorkbenchConversation, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return common.WorkbenchConversation{}, err
	}
	defer tx.Rollback()
	id := common.ID()
	args := append([]any{id}, conversationArgs(scope)...)
	_, err = tx.ExecContext(ctx, `INSERT INTO workbench_assistant_conversations(id,context,task_id,connection_id,source_kind,updated_at)
		VALUES(?,?,?,?,?,?)`, append(args, now)...)
	if err != nil {
		return common.WorkbenchConversation{}, err
	}
	c, err := scanConversation(tx.QueryRowContext(ctx, "SELECT "+conversationFields+" FROM workbench_assistant_conversations WHERE id=? AND "+conversationScope, args...))
	if err != nil {
		return c, err
	}
	return c, tx.Commit()
}

func (s *Store) ListWorkbenchConversations(ctx context.Context, scope common.WorkbenchConversationScope, q string, limit, offset int) ([]common.WorkbenchConversation, error) {
	args := append(conversationArgs(scope), q, q, q, q, limit, offset)
	rows, err := s.db.QueryContext(ctx, "SELECT "+conversationFields+" FROM workbench_assistant_conversations WHERE "+conversationScope+`
		AND (?='' OR instr(lower(title),lower(?))>0 OR EXISTS (
			SELECT 1 FROM workbench_assistant_turns WHERE conversation_id=workbench_assistant_conversations.id
			AND (instr(lower(question),lower(?))>0 OR instr(lower(reply),lower(?))>0)))
		ORDER BY updated_at DESC,id LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []common.WorkbenchConversation{}
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, c)
	}
	return items, rows.Err()
}

func (s *Store) WorkbenchConversation(ctx context.Context, scope common.WorkbenchConversationScope, id string, before int64, limit int) (common.WorkbenchConversationDetail, error) {
	var detail common.WorkbenchConversationDetail
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return detail, err
	}
	defer tx.Rollback()
	detail.Conversation, err = scanConversation(tx.QueryRowContext(ctx, "SELECT "+conversationFields+" FROM workbench_assistant_conversations WHERE id=? AND "+conversationScope, append([]any{id}, conversationArgs(scope)...)...))
	if err != nil {
		return detail, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT sequence,question,reply FROM workbench_assistant_turns
		WHERE conversation_id=? AND (?=0 OR sequence<?) ORDER BY sequence DESC LIMIT ?`, id, before, before, limit+1)
	if err != nil {
		return detail, err
	}
	defer rows.Close()
	detail.Turns = []common.WorkbenchConversationTurn{}
	for rows.Next() {
		var turn common.WorkbenchConversationTurn
		if err := rows.Scan(&turn.Sequence, &turn.Question, &turn.Reply); err != nil {
			return detail, err
		}
		detail.Turns = append(detail.Turns, turn)
	}
	if err := rows.Err(); err != nil {
		return detail, err
	}
	if len(detail.Turns) > limit {
		detail.Turns = detail.Turns[:limit]
		detail.Before = detail.Turns[limit-1].Sequence
	}
	slices.Reverse(detail.Turns)
	return detail, tx.Commit()
}

func (s *Store) DeleteWorkbenchConversation(ctx context.Context, scope common.WorkbenchConversationScope, id string) (bool, error) {
	result, err := s.db.ExecContext(ctx, "DELETE FROM workbench_assistant_conversations WHERE id=? AND "+conversationScope, append([]any{id}, conversationArgs(scope)...)...)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
