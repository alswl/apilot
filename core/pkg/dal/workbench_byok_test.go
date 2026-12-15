package dal

import (
	"path/filepath"
	"testing"
)

func TestWorkbenchBYOKProviderMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "apilot.db")
	old, err := openAtSchema(path, 22)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.db.Exec("INSERT INTO workbench_byok_config VALUES (1, ?, ?, ?)", "https://api.deepseek.com", "deepseek-flash", "synthetic-ref")
	closeErr := old.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("prepare old schema: %v / %v", err, closeErr)
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	config, err := store.WorkbenchBYOKConfig()
	if err != nil || config.Endpoint != "https://api.deepseek.com" || config.Model != "deepseek-flash" ||
		config.CredentialRef != "synthetic-ref" || config.Provider != "" || config.TokenLimitField != "" || len(config.ConfigVersion) != 32 {
		t.Fatalf("old config did not survive migration: %+v / %v", config, err)
	}
}
