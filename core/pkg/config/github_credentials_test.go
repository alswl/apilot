package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGitHubCredentialBackendConfig(t *testing.T) {
	dir := t.TempDir()
	if files, err := UseGitHubCredentialFiles(dir); files || err != nil {
		t.Fatal("missing config must use the default backend")
	}
	for _, test := range []struct {
		name, input    string
		files, invalid bool
	}{
		{name: "file", input: `{"backend":"file"}`, files: true},
		{name: "keychain", input: `{"backend":"keychain"}`},
		{name: "unknown field", input: `{"backend":"file","path":"/tmp"}`, invalid: true},
		{name: "unknown backend", input: `{"backend":"unknown"}`, invalid: true},
		{name: "multiple values", input: `{"backend":"file"} {}`, invalid: true},
		{name: "null", input: "null", invalid: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(dir, "github-credentials.json"), []byte(test.input), 0600); err != nil {
				t.Fatal(err)
			}
			if files, err := UseGitHubCredentialFiles(dir); files != test.files || (err != nil) != test.invalid {
				t.Fatalf("unexpected backend selection: file=%v error=%v", files, err)
			}
		})
	}
}
