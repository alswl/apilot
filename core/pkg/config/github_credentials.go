package config

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// UseGitHubCredentialFiles reads the source hint for a pending legacy GitHub credential import.
func UseGitHubCredentialFiles(dir string) (bool, error) {
	const name = "github-credentials.json"
	path := filepath.Join(dir, name)
	invalid := errors.New("github-credentials.json must be a regular file with a backend of keychain or file")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil || info.Mode() != 0600 {
		return false, invalid
	}
	file, err := os.Open(path)
	if err != nil {
		return false, invalid
	}
	defer file.Close()
	actual, err := file.Stat()
	if err != nil || !os.SameFile(info, actual) || actual.Mode() != 0600 {
		return false, invalid
	}
	var settings struct {
		Backend string `json:"backend"`
	}
	decoder := json.NewDecoder(io.LimitReader(file, 4096))
	decoder.DisallowUnknownFields()
	if info.Size() > 4096 || decoder.Decode(&settings) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return false, invalid
	}
	switch settings.Backend {
	case "file":
		return true, nil
	case "keychain":
		return false, nil
	default:
		return false, invalid
	}
}
