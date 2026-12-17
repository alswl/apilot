package integrations

import "golang.org/x/sys/unix"

func workbenchPiHostSupported() bool {
	version, err := unix.Sysctl("kern.osproductversion")
	return err == nil && workbenchPiMacOSSupported(version)
}
