//go:build !windows

package main

import "time"

func awakeClock() time.Duration { return 0 }

func bootTime() time.Time { return time.Time{} }
