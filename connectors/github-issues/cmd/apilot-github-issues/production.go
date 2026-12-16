//go:build !apilot_controlled_github

package main

import (
	"os"
	"strings"

	"github.com/alswl/apilot/connectors/github-issues/internal/connector"
	"github.com/alswl/apilot/connectors/protocol"
)

func connectorHandler(dir string) (protocol.Handler, error) {
	return connector.NewWithLegacyAccounts(dir, strings.Split(os.Getenv("APILOT_GITHUB_LEGACY_ACCOUNTS"), ",")).Handle, nil
}
