package server

import (
	"bufio"
	"bytes"
	"errors"
	"math"
	"strconv"
	"strings"
)

type cpuCounter struct {
	Total uint64
	Idle  uint64
}

// parseCPUStat parses the aggregate "cpu" line of Linux /proc/stat. guest and
// guest_nice are excluded because the kernel already counts them in user/nice.
func parseCPUStat(data []byte) (cpuCounter, error) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 5 || fields[0] != "cpu" {
			continue
		}
		values := make([]uint64, len(fields)-1)
		for i := 1; i < len(fields); i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				return cpuCounter{}, errors.New("invalid /proc/stat cpu counters")
			}
			values[i-1] = v
		}
		var total uint64
		for i := 0; i < len(values) && i < 8; i++ {
			total += values[i]
		}
		idle := values[3]
		if len(values) > 4 {
			idle += values[4]
		}
		return cpuCounter{Total: total, Idle: idle}, nil
	}
	if err := scanner.Err(); err != nil {
		return cpuCounter{}, err
	}
	return cpuCounter{}, errors.New("aggregate cpu line not found")
}

// parseMemInfo reads MemTotal and MemAvailable from Linux /proc/meminfo, with
// the traditional free+buffers+cached fallback for old kernels.
func parseMemInfo(data []byte) (totalBytes, availableBytes uint64, err error) {
	values := map[string]uint64{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		if key != "MemTotal" && key != "MemAvailable" && key != "MemFree" && key != "Buffers" && key != "Cached" {
			continue
		}
		n, perr := strconv.ParseUint(fields[1], 10, 64)
		if perr != nil {
			return 0, 0, errors.New("invalid /proc/meminfo value")
		}
		if len(fields) >= 3 && strings.EqualFold(fields[2], "kB") {
			n *= 1024
		}
		values[key] = n
	}
	if err := scanner.Err(); err != nil {
		return 0, 0, err
	}
	total := values["MemTotal"]
	if total == 0 {
		return 0, 0, errors.New("MemTotal not found")
	}
	available := values["MemAvailable"]
	if available == 0 {
		available = values["MemFree"] + values["Buffers"] + values["Cached"]
	}
	if available > total {
		available = total
	}
	return total, available, nil
}

// resourcePercent returns used/total as a percentage clamped to 0..100 and
// rounded to one decimal. A zero total is reported as 0 instead of NaN.
func resourcePercent(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	if used > total {
		used = total
	}
	pct := float64(used) * 100 / float64(total)
	return math.Round(pct*10) / 10
}

func clampPercent(pct float64) float64 {
	if math.IsNaN(pct) || pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return math.Round(pct*10) / 10
}
