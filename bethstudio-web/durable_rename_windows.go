//go:build windows

package main

import "golang.org/x/sys/windows"

// renameDurable: MoveFileEx com MOVEFILE_WRITE_THROUGH só volta depois que a troca
// está no disco (o os.Rename do Go não pede isso).
func renameDurable(from, to string) error {
	f, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	t, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(f, t, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
