//go:build linux

package sysinfo

import (
	"bufio"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type cpuSample struct {
	idle  uint64
	total uint64
	valid bool
}

var (
	cpuMu     sync.Mutex
	lastCPU   cpuSample
)

func Collect() (*Status, error) {
	cpuPct := collectCPU()
	mem, swap := collectMemAndSwap()
	disk := collectDisk("/")
	return &Status{
		CPU:  cpuPct,
		Mem:  mem,
		Swap: swap,
		Disk: disk,
	}, nil
}

func readCPUSample() (cpuSample, error) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return cpuSample{}, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	if !scanner.Scan() {
		return cpuSample{}, scanner.Err()
	}
	return parseProcStatLine(scanner.Text()), nil
}

func parseProcStatLine(line string) cpuSample {
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuSample{}
	}
	var vals []uint64
	var total uint64
	for _, field := range fields[1:] {
		v, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			continue
		}
		vals = append(vals, v)
		total += v
	}
	if len(vals) < 4 {
		return cpuSample{}
	}
	idle := vals[3]
	if len(vals) > 4 {
		idle += vals[4] // iowait
	}
	return cpuSample{idle: idle, total: total, valid: true}
}

func computeCPUPercent(prev, curr cpuSample) float64 {
	if !prev.valid || !curr.valid || curr.total <= prev.total {
		return 0
	}
	totalDelta := curr.total - prev.total
	idleDelta := uint64(0)
	if curr.idle > prev.idle {
		idleDelta = curr.idle - prev.idle
	}
	if idleDelta >= totalDelta {
		return 0
	}
	pct := float64(totalDelta-idleDelta) / float64(totalDelta) * 100.0
	if pct < 0 {
		pct = 0
	} else if pct > 100 {
		pct = 100
	}
	return math.Round(pct*100) / 100
}

func collectCPU() float64 {
	cpuMu.Lock()
	prev := lastCPU
	cpuMu.Unlock()

	if !prev.valid {
		s1, err := readCPUSample()
		if err != nil || !s1.valid {
			return 0
		}
		time.Sleep(100 * time.Millisecond)
		s2, err := readCPUSample()
		if err != nil || !s2.valid {
			return 0
		}
		cpuMu.Lock()
		lastCPU = s2
		cpuMu.Unlock()
		return computeCPUPercent(s1, s2)
	}

	curr, err := readCPUSample()
	if err != nil || !curr.valid {
		return 0
	}
	cpuMu.Lock()
	lastCPU = curr
	cpuMu.Unlock()
	return computeCPUPercent(prev, curr)
}

func collectMemAndSwap() (mem Usage, swap Usage) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return
	}
	defer f.Close()

	var memTotal, memAvail, memFree, buffers, cached uint64
	var swapTotal, swapFree uint64
	var hasAvail bool

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		bytes := val * 1024
		switch fields[0] {
		case "MemTotal:":
			memTotal = bytes
		case "MemAvailable:":
			memAvail = bytes
			hasAvail = true
		case "MemFree:":
			memFree = bytes
		case "Buffers:":
			buffers = bytes
		case "Cached:":
			cached = bytes
		case "SwapTotal:":
			swapTotal = bytes
		case "SwapFree:":
			swapFree = bytes
		}
	}

	mem.Total = memTotal
	if hasAvail {
		if memTotal > memAvail {
			mem.Used = memTotal - memAvail
		}
	} else {
		freeSum := memFree + buffers + cached
		if memTotal > freeSum {
			mem.Used = memTotal - freeSum
		}
	}

	swap.Total = swapTotal
	if swapTotal > swapFree {
		swap.Used = swapTotal - swapFree
	}
	return
}

func collectDisk(path string) Usage {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return Usage{}
	}
	bsize := uint64(st.Bsize)
	total := st.Blocks * bsize
	free := st.Bfree * bsize
	var used uint64
	if total > free {
		used = total - free
	}
	return Usage{Total: total, Used: used}
}
