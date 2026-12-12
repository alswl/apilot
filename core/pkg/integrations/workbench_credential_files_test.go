//go:build darwin || linux

package integrations

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
)

func TestWorkbenchCredentialFilesLifecycleAndBoundaries(t *testing.T) {
	ctx := context.Background()
	profile := t.TempDir()
	store := NewWorkbenchCredentialFiles(profile)
	const ref = "00000000000000000000000000000001"
	assertCode := func(err error, want string) {
		t.Helper()
		if err == nil || common.ProtocolError(err).Code != want {
			t.Fatalf("expected %s, got %v", want, err)
		}
	}
	assertValue := func(store WorkbenchCredentialStore, want string) {
		t.Helper()
		got, err := store.Get(ctx, ref)
		if err != nil || got != want {
			t.Fatal("expected credential value unavailable")
		}
	}
	updater := store.(WorkbenchCredentialUpdater)
	assertCode(updater.Replace(ctx, ref, "replacement"), "NOT_FOUND")
	assertCode(store.Put(ctx, "../outside", "fixture"), "INVALID_ARGUMENT")
	if err := store.Put(ctx, ref, "fixture"); err != nil {
		t.Fatal(err)
	}
	assertCode(store.Put(ctx, ref, "duplicate"), "CONFLICT")
	assertValue(store, "fixture")
	if err := updater.Replace(ctx, ref, "replacement"); err != nil {
		t.Fatal(err)
	}
	reopened := NewWorkbenchCredentialFiles(profile)
	assertValue(reopened, "replacement")
	dir := filepath.Join(profile, githubCredentialDirectory)
	target := filepath.Join(dir, ref)
	for path, mode := range map[string]os.FileMode{dir: os.ModeDir | 0700, target: 0600} {
		info, err := os.Lstat(path)
		if err != nil || info.Mode() != mode {
			t.Fatalf("unsafe mode for %s", filepath.Base(path))
		}
	}
	pending := filepath.Join(dir, ".pending-"+ref)
	if err := os.WriteFile(pending, []byte("interrupted fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	refs, err := reopened.List(ctx)
	if err != nil || !slices.Equal(refs, []string{ref}) {
		t.Fatal("unexpected credential inventory")
	}
	if _, err := os.Lstat(pending); !os.IsNotExist(err) {
		t.Fatal("interrupted credential staging file was not removed")
	}
	if err := os.Chmod(target, 0644); err != nil {
		t.Fatal(err)
	}
	_, err = reopened.Get(ctx, ref)
	assertCode(err, "SOURCE_UNAVAILABLE")
	if err := os.Chmod(target, 0600); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Delete(ctx, ref); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Delete(ctx, ref); err != nil {
		t.Fatal(err)
	}
	_, err = reopened.Get(ctx, ref)
	assertCode(err, "NOT_FOUND")

	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, target); err != nil {
		t.Fatal(err)
	}
	_, err = reopened.Get(ctx, ref)
	assertCode(err, "SOURCE_UNAVAILABLE")
	assertCode(reopened.(WorkbenchCredentialUpdater).Replace(ctx, ref, "replacement"), "SOURCE_UNAVAILABLE")
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), dir); err != nil {
		t.Fatal(err)
	}
	_, err = reopened.List(ctx)
	assertCode(err, "SOURCE_UNAVAILABLE")
}
