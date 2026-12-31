//go:build linux

package server

import (
	"os"
	"sync"
	"syscall"
	"time"
)

var cpuSampler struct {
	mu       sync.Mutex
	last     cpuCounter
	haveLast bool
}

func sampleCPUPercent() (float64, error) {
	cpuSampler.mu.Lock()
	defer cpuSampler.mu.Unlock()
	read := func() (cpuCounter, error) {
		data, err := os.ReadFile("/proc/stat")
		if err != nil {
			return cpuCounter{}, err
		}
		return parseCPUStat(data)
	}
	current, err := read()
	if err != nil {
		return 0, err
	}
	if !cpuSampler.haveLast {
		cpuSampler.last = current
		cpuSampler.haveLast = true
		// First request: take a short second sample so the UI has a number
		// immediately instead of showing zero until the next poll.
		time.Sleep(100 * time.Millisecond)
		current, err = read()
		if err != nil {
			return 0, err
		}
	}
	previous := cpuSampler.last
	cpuSampler.last = current
	if current.Total <= previous.Total {
		return 0, nil
	}
	totalDelta := current.Total - previous.Total
	idleDelta := uint64(0)
	if current.Idle > previous.Idle {
		idleDelta = current.Idle - previous.Idle
	}
	if idleDelta > totalDelta {
		idleDelta = totalDelta
	}
	return clampPercent(float64(totalDelta-idleDelta) * 100 / float64(totalDelta)), nil
}

func readHostResources() hostResourceSnapshot {
	cpuPct, err := sampleCPUPercent()
	if err != nil {
		return hostResourceSnapshot{}
	}
	memData, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return hostResourceSnapshot{}
	}
	memTotal, memAvailable, err := parseMemInfo(memData)
	if err != nil || memTotal == 0 {
		return hostResourceSnapshot{}
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs("/", &stat); err != nil {
		return hostResourceSnapshot{}
	}
	blockSize := uint64(stat.Bsize)
	diskTotal := stat.Blocks * blockSize
	diskFree := stat.Bavail * blockSize
	if diskTotal == 0 {
		return hostResourceSnapshot{}
	}
	if diskFree > diskTotal {
		diskFree = diskTotal
	}
	memUsed := memTotal - memAvailable
	diskUsed := diskTotal - diskFree
	return hostResourceSnapshot{
		Available:        true,
		CPUPercent:       cpuPct,
		MemoryTotalBytes: memTotal,
		MemoryUsedBytes:  memUsed,
		MemoryPercent:    resourcePercent(memUsed, memTotal),
		DiskTotalBytes:   diskTotal,
		DiskUsedBytes:    diskUsed,
		DiskPercent:      resourcePercent(diskUsed, diskTotal),
	}
}
