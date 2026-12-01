package main

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procUnbiased = windows.NewLazySystemDLL("kernel32.dll").NewProc("QueryUnbiasedInterruptTime")
	procTick64   = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTickCount64")
)

// awakeClock: tempo em que o PC não esteve suspenso (0 = não se sabe).
func awakeClock() time.Duration {
	var t uint64
	if r, _, _ := procUnbiased.Call(uintptr(unsafe.Pointer(&t))); r == 0 {
		return 0
	}
	return time.Duration(t) * 100
}

// processAlive: o processo ainda existe (o pid pode ter sido reaproveitado).
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ev, _ := windows.WaitForSingleObject(h, 0)
	return ev == uint32(windows.WAIT_TIMEOUT)
}

// bootTime: quando o Windows ligou (o contador inclui a suspensão).
func bootTime() time.Time {
	r, _, _ := procTick64.Call()
	if r == 0 {
		return time.Time{}
	}
	return time.Now().Add(-time.Duration(r) * time.Millisecond)
}
