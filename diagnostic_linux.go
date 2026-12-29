package main

import (
	"fmt"
	"os"
	"syscall"
)

func processUsage() usage {
	u := usage{PrivateKiB: -1, GDI: -1, Handles: -1, CPUms: -1, ResidentKiB: -1}
	var r syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &r) == nil {
		u.CPUms = (r.Utime.Nano() + r.Stime.Nano()) / 1000000
	}
	if ds, e := os.ReadDir("/proc/self/fd"); e == nil {
		u.Handles = int64(len(ds))
	}
	var total, rss int64
	if b, e := os.ReadFile("/proc/self/statm"); e == nil {
		if n, _ := fmt.Sscan(string(b), &total, &rss); n == 2 {
			u.ResidentKiB = rss * int64(os.Getpagesize()) / 1024
		}
	}
	return u
}

func offlineVoice() string { return "n/a" }

func installerReadyMS() int64 { return -1 }
