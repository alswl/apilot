package connector

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

type runtimeCredentials struct {
	dir     string
	legacy  map[string]bool
	readOld func(string, string) ([]byte, error)
}

func (s runtimeCredentials) directory() (string, error) {
	if !filepath.IsAbs(s.dir) || filepath.Clean(s.dir) != s.dir {
		return "", os.ErrPermission
	}
	// Check the existing namespace before constructing a child path.
	info, err := os.Lstat(s.dir)
	if err != nil || info.Mode() != os.ModeDir|0700 || !ownsCredentialFile(info) {
		return "", os.ErrPermission
	}
	dir := filepath.Join(s.dir, "runtime-credentials")
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	info, err = os.Lstat(dir)
	if err != nil || info.Mode() != os.ModeDir|0700 || !ownsCredentialFile(info) {
		return "", os.ErrPermission
	}
	return dir, syncCredentialDir(s.dir)
}

func syncCredentialDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func readPrivateCredential(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode() != 0600 || !ownsCredentialFile(info) || info.Size() > 64<<10 {
		return nil, os.ErrPermission
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	actual, err := file.Stat()
	if err != nil || !os.SameFile(info, actual) || actual.Mode() != 0600 {
		return nil, os.ErrPermission
	}
	return io.ReadAll(io.LimitReader(file, (64<<10)+1))
}

func writePrivateCredential(dir, name string, payload []byte, replace bool) error {
	target := filepath.Join(dir, name)
	if info, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		if err != nil || info.Mode() != 0600 || !ownsCredentialFile(info) {
			return os.ErrPermission
		}
		if !replace {
			return os.ErrExist
		}
	}
	file, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err = file.Chmod(0600); err == nil {
		_, err = file.Write(payload)
	}
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if replace {
		err = os.Rename(file.Name(), target)
	} else {
		err = os.Link(file.Name(), target)
	}
	if err != nil {
		return err
	}
	return syncCredentialDir(dir)
}

const authorityMarker = "runtime-v1"

func (s runtimeCredentials) load(namespace, account string) ([]byte, error) {
	dir, err := s.directory()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, account)
	marker, err := readPrivateCredential(filepath.Join(s.dir, account+".runtime-authority"))
	if err == nil {
		if string(marker) != authorityMarker {
			return nil, os.ErrPermission
		}
		value, err := readPrivateCredential(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil, errNoCredential
		}
		return value, err
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if !s.legacy[account] {
		return nil, errNoCredential
	}
	value, err := s.readOld(namespace, account)
	if err != nil {
		return nil, err
	}
	var decoded storedCredential
	if len(value) > 64<<10 || json.Unmarshal(value, &decoded) != nil || decoded.Access == "" {
		return nil, os.ErrInvalid
	}
	if err := writePrivateCredential(dir, account, value, false); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	staged, err := readPrivateCredential(path)
	if err != nil || !bytes.Equal(value, staged) {
		return nil, os.ErrPermission
	}
	if err := syncCredentialDir(dir); err != nil {
		return nil, err
	}
	if err := writePrivateCredential(s.dir, account+".runtime-authority", []byte(authorityMarker), false); err != nil {
		return nil, err
	}
	return staged, nil
}

func (s runtimeCredentials) save(_ string, account string, payload []byte) error {
	dir, err := s.directory()
	if err != nil {
		return err
	}
	// Explicit login and runtime mutation supersede any legacy source.
	if err = writePrivateCredential(s.dir, account+".runtime-authority", []byte(authorityMarker), true); err != nil {
		return err
	}
	return writePrivateCredential(dir, account, payload, true)
}
