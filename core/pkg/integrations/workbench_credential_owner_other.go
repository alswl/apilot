//go:build !darwin && !linux

package integrations

import "os"

func credentialFileOwned(os.FileInfo) bool { return false }
