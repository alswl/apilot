package dal

import "context"

func (s *Store) WorkbenchCredentialImportPending(ctx context.Context, family, ref string) (bool, error) {
	var pending bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM workbench_credential_imports i
		WHERE i.family = ? AND i.credential_ref = ?
		AND ((i.family = 'byok' AND EXISTS (
			SELECT 1 FROM workbench_byok_config c WHERE c.credential_ref = i.credential_ref AND c.config_version <> ''
		)) OR (i.family = 'github' AND EXISTS (
			SELECT 1 FROM workbench_github_connections c WHERE c.credential_ref = i.credential_ref
		)))
	)`, family, ref).Scan(&pending)
	return pending, err
}

func (s *Store) FinishWorkbenchCredentialImport(ctx context.Context, family, ref string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM workbench_credential_imports WHERE family = ? AND credential_ref = ?", family, ref)
	return err
}

// WorkbenchLegacyGitHubIssuesAccounts returns the upgrade-time bound identities.
func (s *Store) WorkbenchLegacyGitHubIssuesAccounts() ([]string, error) {
	rows, err := s.db.Query("SELECT credential_ref FROM workbench_credential_imports WHERE family = 'github-issues' ORDER BY credential_ref")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var accounts []string
	for rows.Next() {
		var account string
		if err := rows.Scan(&account); err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	return accounts, rows.Err()
}
