//go:build !windows

package main

import (
	"os"
	"path/filepath"
)

// renameDurable: rename e depois fsync da pasta, para a troca também chegar ao disco.
func renameDurable(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(to)); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
