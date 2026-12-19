//go:build !windows

package client

import "os"

func createSessionTemp(dir string) (*os.File, error) {
	return os.CreateTemp(dir, ".session-*.json")
}

func replaceSession(tmp, path string) error {
	return os.Rename(tmp, path)
}

func readSession(path string) ([]byte, error) {
	return os.ReadFile(path)
}
