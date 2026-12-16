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
	profile, directory string
	mu                 sync.Mutex
}

func NewWorkbenchCredentialFiles(profile string) WorkbenchCredentialStore {
	return &workbenchCredentialFiles{profile: profile, directory: githubCredentialDirectory}
}

func WorkbenchCredentialProfileOwned(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir() && credentialFileOwned(info)
}

func NewWorkbenchRuntimeCredentialFiles(profile, family string) *workbenchCredentialFiles {
	return &workbenchCredentialFiles{profile: profile, directory: family + "-runtime-credentials"}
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
		return common.Err("SOURCE_UNAVAILABLE", "Credential file operation failed")
	}
}

func (s *workbenchCredentialFiles) openDirectory(create bool) (*os.Root, error) {
	info, err := os.Lstat(s.profile)
	if err != nil || !info.IsDir() || !credentialFileOwned(info) ||
		(s.directory != githubCredentialDirectory && info.Mode() != os.ModeDir|0700) {
		return nil, fileCredentialError(os.ErrPermission)
	}
	profile, err := os.OpenRoot(s.profile)
	if err != nil {
		return nil, fileCredentialError(os.ErrPermission)
	}
	defer profile.Close()
	actual, err := profile.Stat(".")
	if err != nil || !os.SameFile(info, actual) {
		return nil, fileCredentialError(os.ErrPermission)
	}
	if create {
		if err := profile.Mkdir(s.directory, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, fileCredentialError(err)
		}
		if err := syncCredentialDirectory(profile); err != nil {
			return nil, fileCredentialError(err)
		}
	}
	info, err = profile.Lstat(s.directory)
	if err != nil {
		return nil, fileCredentialError(err)
	}
	if info.Mode() != os.ModeDir|0700 || !credentialFileOwned(info) {
		return nil, fileCredentialError(os.ErrPermission)
	}
	root, err := profile.OpenRoot(s.directory)
	if err != nil {
		return nil, fileCredentialError(os.ErrPermission)
	}
	actual, err = root.Stat(".")
	if err != nil || !os.SameFile(info, actual) || actual.Mode() != os.ModeDir|0700 || !credentialFileOwned(actual) {
		root.Close()
		return nil, fileCredentialError(os.ErrPermission)
	}
	return root, nil
}

func syncCredentialDirectory(root *os.Root) error {
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func credentialFileInfo(root *os.Root, ref string) (os.FileInfo, error) {
	info, err := root.Lstat(ref)
	if err == nil && (info.Mode() != 0600 || !credentialFileOwned(info)) {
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
	root, err := s.openDirectory(true)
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
		err = root.Rename(temp, ref)
	} else {
		err = root.Link(temp, ref)
	}
	if err == nil || errors.Is(err, os.ErrExist) {
		if syncErr := syncCredentialDirectory(root); syncErr != nil {
			return fileCredentialError(syncErr)
		}
	}
	return fileCredentialError(err)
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
	root, err := s.openDirectory(false)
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
	root, err := s.openDirectory(false)
	if err != nil && common.ProtocolError(err).Code == "NOT_FOUND" {
		return nil
	}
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
	if err := root.Remove(ref); err != nil {
		return fileCredentialError(err)
	}
	return fileCredentialError(syncCredentialDirectory(root))
}

func (s *workbenchCredentialFiles) List(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := s.openDirectory(false)
	if err != nil && common.ProtocolError(err).Code == "NOT_FOUND" {
		return nil, nil
	}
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
