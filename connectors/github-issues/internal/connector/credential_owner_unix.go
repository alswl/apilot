//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package connector

import (
	"os"
	"syscall"
)

func ownsCredentialFile(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid())
}
