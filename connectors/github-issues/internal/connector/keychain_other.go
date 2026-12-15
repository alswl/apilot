//go:build !darwin || !cgo

package connector

import "errors"

func readCredential(string, string) ([]byte, error) {
	return nil, errors.New("GitHub Keychain is unavailable on this build")
}
