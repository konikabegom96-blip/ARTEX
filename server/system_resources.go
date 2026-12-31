package server

import (
	"net/http"
	"runtime"
	"time"
)

type hostResourceSnapshot struct {
	Available        bool    `json:"available"`
	CPUPercent       float64 `json:"cpu_percent"`
	MemoryTotalBytes uint64  `json:"memory_total_bytes"`
	MemoryUsedBytes  uint64  `json:"memory_used_bytes"`
	MemoryPercent    float64 `json:"memory_percent"`
	DiskTotalBytes   uint64  `json:"disk_total_bytes"`
	DiskUsedBytes    uint64  `json:"disk_used_bytes"`
	DiskPercent      float64 `json:"disk_percent"`
}

type runtimeResourceSnapshot struct {
	GoVersion      string  `json:"go_version"`
	CPUs           int     `json:"cpus"`
	GOMAXPROCS     int     `json:"gomaxprocs"`
	Goroutines     int     `json:"goroutines"`
	HeapAllocBytes uint64  `json:"heap_alloc_bytes"`
	HeapInuseBytes uint64  `json:"heap_inuse_bytes"`
	HeapObjects    uint64  `json:"heap_objects"`
	UptimeSeconds  float64 `json:"uptime_seconds"`
}

type systemResourceSnapshot struct {
	Host    hostResourceSnapshot    `json:"host"`
	Runtime runtimeResourceSnapshot `json:"runtime"`
}

var processStartedAt = time.Now()

func currentSystemResources() systemResourceSnapshot {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return systemResourceSnapshot{
		Host: readHostResources(),
		Runtime: runtimeResourceSnapshot{
			GoVersion:      runtime.Version(),
			CPUs:           runtime.NumCPU(),
			GOMAXPROCS:     runtime.GOMAXPROCS(0),
			Goroutines:     runtime.NumGoroutine(),
			HeapAllocBytes: ms.HeapAlloc,
			HeapInuseBytes: ms.HeapInuse,
			HeapObjects:    ms.HeapObjects,
			UptimeSeconds:  time.Since(processStartedAt).Seconds(),
		},
	}
}

// systemResources exposes Go runtime figures everywhere and Linux host CPU,
// memory and root-filesystem usage where /proc and statfs are available.
func (s *Server) systemResources(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, currentSystemResources())
}
