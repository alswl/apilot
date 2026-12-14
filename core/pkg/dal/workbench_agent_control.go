package dal

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/alswl/apilot/core/pkg/common"
)

func (s *Store) SaveWorkbenchAgentControl(d common.WorkbenchAgentControlDelegation) error {
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO workbench_agent_delegations (id, ledger_json) VALUES (?, ?)
ON CONFLICT (id) DO UPDATE SET ledger_json = excluded.ledger_json`, d.ID, string(data))
	return err
}

func (s *Store) WorkbenchAgentControl(id string) (common.WorkbenchAgentControlDelegation, error) {
	var d common.WorkbenchAgentControlDelegation
	var data []byte
	err := s.db.QueryRow("SELECT ledger_json FROM workbench_agent_delegations WHERE id = ?", id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return d, common.Err("NOT_FOUND", "Delegation not found")
	}
	if err != nil {
		return d, err
	}
	err = json.Unmarshal(data, &d)
	return d, err
}

func (s *Store) WorkbenchAgentControlIDs() ([]string, error) {
	rows, err := s.db.Query("SELECT id FROM workbench_agent_delegations WHERE EXISTS (SELECT 1 FROM json_each(ledger_json, '$.proposals') WHERE json_extract(value, '$.status') = 'granted') ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
