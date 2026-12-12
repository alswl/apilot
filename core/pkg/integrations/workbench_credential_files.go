package integrations

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync"

	"github.com/alswl/apilot/core/pkg/common"
)

const githubCredentialDirectory = "github-credentials"

type workbenchCredentialFiles struct {
	profile string
	mu      sync.Mutex
}

func NewWorkbenchCredentialFiles(profile string) WorkbenchCredentialStore {
	return &workbenchCredentialFiles{profile: profile}
}

func validCredentialFileRef(ref string) bool {
	_, err := hex.DecodeString(ref)
	return len(ref) == 32 && err == nil && ref == strings.ToLower(ref)
}

func fileCredentialError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, os.ErrNotExist):
		return common.Err("NOT_FOUND", "Credential was not found")
	case errors.Is(err, os.ErrExist):
		return common.Err("CONFLICT", "Credential already exists")
	default:
		return common.Err("SOURCE_UNAVAILABLE", "GitHub credential file operation failed")
	}
}

func (s *workbenchCredentialFiles) openDirectory() (*os.Root, error) {
	profile, err := os.OpenRoot(s.profile)
	if err != nil {
		return nil, fileCredentialError(os.ErrPermission)
	}
	defer profile.Close()
	if err := profile.Mkdir(githubCredentialDirectory, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, fileCredentialError(os.ErrPermission)
	}
	info, err := profile.Lstat(githubCredentialDirectory)
	if err != nil || info.Mode() != os.ModeDir|0700 {
		return nil, fileCredentialError(os.ErrPermission)
	}
	root, err := profile.OpenRoot(githubCredentialDirectory)
	if err != nil {
		return nil, fileCredentialError(os.ErrPermission)
	}
	actual, err := root.Stat(".")
	if err != nil || !os.SameFile(info, actual) || actual.Mode() != os.ModeDir|0700 {
		root.Close()
		return nil, fileCredentialError(os.ErrPermission)
	}
	return root, nil
}

func credentialFileInfo(root *os.Root, ref string) (os.FileInfo, error) {
	info, err := root.Lstat(ref)
	if err == nil && info.Mode() != 0600 {
		return nil, os.ErrPermission
	}
	return info, err
}

func (s *workbenchCredentialFiles) Put(ctx context.Context, ref, value string) error {
	return s.write(ctx, ref, value, false)
}

func (s *workbenchCredentialFiles) Replace(ctx context.Context, ref, value string) error {
	return s.write(ctx, ref, value, true)
}

func (s *workbenchCredentialFiles) write(ctx context.Context, ref, value string, replace bool) error {
	if !validCredentialFileRef(ref) || value == "" {
		return common.Err("INVALID_ARGUMENT", "Invalid credential reference or empty value")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := s.openDirectory()
	if err != nil {
		return err
	}
	defer root.Close()
	if replace {
		if _, err := credentialFileInfo(root, ref); err != nil {
			return fileCredentialError(err)
		}
	}
	temp := ".pending-" + common.ID()
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fileCredentialError(err)
	}
	defer root.Remove(temp)
	// Set the exact owner permissions even if the service uses a restrictive umask.
	err = file.Chmod(0600)
	if err == nil {
		_, err = io.WriteString(file, value)
	}
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return fileCredentialError(err)
	}
	if replace {
		return fileCredentialError(root.Rename(temp, ref))
	}
	return fileCredentialError(root.Link(temp, ref))
}

func (s *workbenchCredentialFiles) Get(ctx context.Context, ref string) (string, error) {
	if !validCredentialFileRef(ref) {
		return "", common.Err("INVALID_ARGUMENT", "Invalid credential reference")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	root, err := s.openDirectory()
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := credentialFileInfo(root, ref)
	if err != nil {
		return "", fileCredentialError(err)
	}
	file, err := root.Open(ref)
	if err != nil {
		return "", fileCredentialError(err)
	}
	defer file.Close()
	actual, err := file.Stat()
	if err != nil || !os.SameFile(info, actual) || actual.Mode() != 0600 {
		return "", fileCredentialError(os.ErrPermission)
	}
	value, err := io.ReadAll(file)
	return string(value), fileCredentialError(err)
}

func (s *workbenchCredentialFiles) Delete(ctx context.Context, ref string) error {
	if !validCredentialFileRef(ref) {
		return common.Err("INVALID_ARGUMENT", "Invalid credential reference")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := s.openDirectory()
	if err != nil {
		return err
	}
	defer root.Close()
	_, err = credentialFileInfo(root, ref)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fileCredentialError(err)
	}
	return fileCredentialError(root.Remove(ref))
}

func (s *workbenchCredentialFiles) List(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := s.openDirectory()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, fileCredentialError(err)
	}
	refs := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if ref, pending := strings.CutPrefix(name, ".pending-"); pending && validCredentialFileRef(ref) {
			if err := root.Remove(name); err != nil {
				return nil, fileCredentialError(err)
			}
		}
		if validCredentialFileRef(name) {
			refs = append(refs, name)
		}
	}
	return refs, nil
}
