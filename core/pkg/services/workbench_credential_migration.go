package services

import (
	"context"
	"strings"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/config"
	"github.com/alswl/apilot/core/pkg/integrations"
)

type credentialReader interface {
	Get(context.Context, string) (string, error)
}

type runtimeCredentialStore interface {
	integrations.WorkbenchCredentialStore
	integrations.WorkbenchCredentialUpdater
}

type credentialImportLedger interface {
	WorkbenchCredentialImportPending(context.Context, string, string) (bool, error)
	FinishWorkbenchCredentialImport(context.Context, string, string) error
}

// The profile lease excludes old Core writers. The gate covers import and
// retirement; an entry absent from the upgrade ledger is never read from legacy.
type migratingCredentials struct {
	runtimeCredentialStore
	ledger credentialImportLedger
	family string
	legacy func() (credentialReader, error)
	gate   chan struct{}
}

func (s *Service) runtimeCredentials(family string, legacy credentialReader) integrations.WorkbenchCredentialStore {
	runtime := integrations.NewWorkbenchRuntimeCredentialFiles(s.dir, family)
	ledger, ok := s.store.(credentialImportLedger)
	if !ok {
		return runtime
	}
	return &migratingCredentials{runtimeCredentialStore: runtime, ledger: ledger, family: family,
		gate: make(chan struct{}, 1), legacy: func() (credentialReader, error) {
			if family == "github" {
				files, err := config.UseGitHubCredentialFiles(s.dir)
				if err != nil {
					return nil, err
				}
				if files {
					return integrations.NewWorkbenchCredentialFiles(s.dir), nil
				}
			}
			if legacy != nil {
				return legacy, nil
			}
			namespace, err := integrations.WorkbenchCredentialNamespace(s.dir)
			if err != nil {
				return nil, err
			}
			if family == "byok" {
				namespace = strings.Replace(namespace, ".github.", ".byok.", 1)
			}
			return integrations.NewWorkbenchKeychain(namespace), nil
		}}
}

func (s *migratingCredentials) enter(ctx context.Context) error {
	select {
	case s.gate <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *migratingCredentials) Get(ctx context.Context, ref string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.enter(ctx); err != nil {
		return "", err
	}
	defer func() { <-s.gate }()
	pending, err := s.ledger.WorkbenchCredentialImportPending(ctx, s.family, ref)
	if err != nil {
		return "", credentialImportUnavailable()
	}
	if !pending {
		return s.runtimeCredentialStore.Get(ctx, ref)
	}
	source, err := s.legacy()
	if err != nil {
		return "", credentialImportUnavailable()
	}
	value, err := source.Get(ctx, ref)
	if err != nil {
		if common.ProtocolError(err).Code == "NOT_FOUND" {
			return "", err
		}
		return "", credentialImportUnavailable()
	}
	if err = s.runtimeCredentialStore.Put(ctx, ref, value); err != nil && common.ProtocolError(err).Code != "CONFLICT" {
		return "", credentialImportUnavailable()
	}
	staged, err := s.runtimeCredentialStore.Get(ctx, ref)
	if err != nil || staged != value || s.ledger.FinishWorkbenchCredentialImport(ctx, s.family, ref) != nil {
		return "", credentialImportUnavailable()
	}
	return staged, nil
}

func credentialImportUnavailable() error {
	return common.Err("SOURCE_UNAVAILABLE", "Existing credential could not be migrated; retry when its storage is available")
}

func (s *migratingCredentials) Delete(ctx context.Context, ref string) error {
	if err := s.enter(ctx); err != nil {
		return err
	}
	defer func() { <-s.gate }()
	if err := s.ledger.FinishWorkbenchCredentialImport(ctx, s.family, ref); err != nil {
		return credentialImportUnavailable()
	}
	return s.runtimeCredentialStore.Delete(ctx, ref)
}
