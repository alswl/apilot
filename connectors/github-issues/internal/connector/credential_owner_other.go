//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd)

package connector

import "os"

func ownsCredentialFile(os.FileInfo) bool { return false }
