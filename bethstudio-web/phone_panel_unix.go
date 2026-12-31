//go:build linux || darwin

package main

import "golang.org/x/sys/unix"

func panelRootDisk() *panelDisk {
	var fs unix.Statfs_t
	if unix.Statfs("/", &fs) != nil || fs.Blocks == 0 {
		return nil
	}
	return &panelDisk{"/", fs.Blocks * uint64(fs.Bsize), fs.Bavail * uint64(fs.Bsize)}
}
