package dal

import (
	"database/sql"
	"errors"

	"github.com/alswl/apilot/core/pkg/common"
)

func (s *Store) WorkbenchBYOKConfig() (common.WorkbenchBYOKConfigRecord, error) {
	var config common.WorkbenchBYOKConfigRecord
	err := s.db.QueryRow("SELECT endpoint, model, credential_ref, provider, token_limit_field FROM workbench_byok_config WHERE id = 1").
		Scan(&config.Endpoint, &config.Model, &config.CredentialRef, &config.Provider, &config.TokenLimitField)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return config, err
}

func (s *Store) SaveWorkbenchBYOKConfig(config common.WorkbenchBYOKConfigRecord) error {
	_, err := s.db.Exec(`INSERT INTO workbench_byok_config(id, endpoint, model, credential_ref, provider, token_limit_field) VALUES (1, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET endpoint = excluded.endpoint, model = excluded.model, credential_ref = excluded.credential_ref,
provider = excluded.provider, token_limit_field = excluded.token_limit_field`,
		config.Endpoint, config.Model, config.CredentialRef, config.Provider, config.TokenLimitField)
	return err
}
