//go:build !windows

package main

import "time"

func waitProcessExit(pid uint32) (uint32, time.Time, bool) { return 0, time.Time{}, false }

func systemExitState() hostExitState { return hostExitState{} }
