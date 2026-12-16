//go:build darwin || linux

package integrations

import (
	"os"
	"syscall"
)

func credentialFileOwned(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid())
}
