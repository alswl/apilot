package services

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/integrations"
)

type testCredentialImportLedger struct {
	pending     bool
	blockCommit bool
}

func (l *testCredentialImportLedger) WorkbenchCredentialImportPending(context.Context, string, string) (bool, error) {
	return l.pending, nil
}
func (l *testCredentialImportLedger) FinishWorkbenchCredentialImport(context.Context, string, string) error {
	if l.blockCommit {
		return common.Err("SOURCE_UNAVAILABLE", "fixture commit interrupted")
	}
	l.pending = false
	return nil
}

type testLegacyCredentialReader func(context.Context, string) (string, error)

func (f testLegacyCredentialReader) Get(ctx context.Context, ref string) (string, error) {
	return f(ctx, ref)
}

func TestWorkbenchCredentialMigrationResumeConcurrentAndRetire(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ref := common.ID()
	const value = "synthetic-307-legacy"
	ledger := &testCredentialImportLedger{pending: true, blockCommit: true}
	var oldReads atomic.Int32
	open := func(read credentialReader) *migratingCredentials {
		return &migratingCredentials{
			runtimeCredentialStore: integrations.NewWorkbenchRuntimeCredentialFiles(dir, "github"),
			ledger:                 ledger, family: "github", gate: make(chan struct{}, 1),
			legacy: func() (credentialReader, error) { return read, nil },
		}
	}
	old := testLegacyCredentialReader(func(_ context.Context, got string) (string, error) {
		if got != ref {
			t.Error("migration read a foreign reference")
		}
		oldReads.Add(1)
		return value, nil
	})
	migrator := open(old)
	if _, err := migrator.Get(ctx, ref); common.ProtocolError(err).Code != "SOURCE_UNAVAILABLE" || !ledger.pending {
		t.Fatal("staging was published despite a failed commit")
	}
	ledger.blockCommit = false
	migrator = open(old)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if got, err := migrator.Get(ctx, ref); err != nil || got != value {
				t.Error("resuming import did not return the expected synthetic value", err)
			}
		})
	}
	wg.Wait()
	if oldReads.Load() != 2 {
		t.Fatal("concurrent migration did not share the committed result")
	}
	trap := testLegacyCredentialReader(func(context.Context, string) (string, error) {
		t.Fatal("committed profile accessed its legacy store")
		return "", nil
	})
	migrator = open(trap)
	if err := migrator.Replace(ctx, ref, "synthetic-replacement"); err != nil {
		t.Fatal(err)
	}
	if err := migrator.Delete(ctx, ref); err != nil {
		t.Fatal(err)
	}
	if _, err := open(trap).Get(ctx, ref); common.ProtocolError(err).Code != "NOT_FOUND" {
		t.Fatal("retired credential was restored")
	}
}

func TestWorkbenchCredentialMigrationDoesNotOverwriteStagedCollision(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	ref := common.ID()
	runtime := integrations.NewWorkbenchRuntimeCredentialFiles(dir, "byok")
	if err := runtime.Put(ctx, ref, "synthetic-collision"); err != nil {
		t.Fatal(err)
	}
	ledger := &testCredentialImportLedger{pending: true}
	migrator := &migratingCredentials{
		runtimeCredentialStore: runtime, ledger: ledger, family: "byok", gate: make(chan struct{}, 1),
		legacy: func() (credentialReader, error) {
			return testLegacyCredentialReader(func(context.Context, string) (string, error) {
				return "synthetic-old", nil
			}), nil
		},
	}
	if _, err := migrator.Get(ctx, ref); common.ProtocolError(err).Code != "SOURCE_UNAVAILABLE" || !ledger.pending {
		t.Fatal("a conflicting destination was admitted")
	}
	if got, err := runtime.Get(ctx, ref); err != nil || got != "synthetic-collision" {
		t.Fatal("a conflicting destination was overwritten", err)
	}
}
