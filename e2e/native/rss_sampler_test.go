//go:build linux

package native

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// startRSSSampler measures resident memory for the test/app trees and the
// verified Xvfb process tree.
func startRSSSampler(rootPIDs []int, xserver xvfbProcess) func() (uint64, error) {
	stop := make(chan struct{})
	type result struct {
		peak uint64
		err  error
	}
	done := make(chan result, 1)
	go func() {
		var peak uint64
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				done <- result{peak: peak}
				return
			case <-ticker.C:
				if err := xserver.verify(); err != nil {
					done <- result{peak: peak, err: err}
					return
				}
				value := processTreeRSS(rootPIDs, xserver.pid)
				if err := xserver.verify(); err != nil {
					done <- result{peak: peak, err: err}
					return
				}
				if value > peak {
					peak = value
				}
			}
		}
	}()
	var once sync.Once
	var sampled result
	return func() (uint64, error) {
		once.Do(func() { close(stop); sampled = <-done })
		return sampled.peak, sampled.err
	}
}

func processTreeRSS(rootPIDs []int, xvfbPID int) uint64 {
	entries, _ := os.ReadDir("/proc")
	parents := make(map[int]int)
	rss := make(map[int]uint64)
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "stat"))
		if err != nil {
			continue
		}
		closeName := strings.LastIndexByte(string(stat), ')')
		if closeName < 0 {
			continue
		}
		fields := strings.Fields(string(stat[closeName+1:]))
		if len(fields) < 2 {
			continue
		}
		parents[pid], _ = strconv.Atoi(fields[1])
		status, _ := os.ReadFile(filepath.Join("/proc", entry.Name(), "status"))
		for _, line := range strings.Split(string(status), "\n") {
			if strings.HasPrefix(line, "VmRSS:") {
				parts := strings.Fields(line)
				if len(parts) > 1 {
					rss[pid], _ = strconv.ParseUint(parts[1], 10, 64)
				}
				break
			}
		}
	}
	roots := append([]int(nil), rootPIDs...)
	roots = append(roots, xvfbPID)
	var total uint64
	for pid := range rss {
		for _, root := range roots {
			for ancestor := pid; ancestor != 0; ancestor = parents[ancestor] {
				if ancestor == root {
					total += rss[pid]
					goto counted
				}
			}
		}
	counted:
	}
	return total
}
