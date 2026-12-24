//go:build linux

package sysinfo

import "testing"

func TestComputeCPUPercent(t *testing.T) {
	s1 := parseProcStatLine("cpu  100 0 100 800 0 0 0 0 0 0")
	s2 := parseProcStatLine("cpu  150 0 150 900 0 0 0 0 0 0")
	// total delta = 200, idle delta = 100 => 50%
	if got := computeCPUPercent(s1, s2); got != 50 {
		t.Fatalf("expected 50%%, got %v", got)
	}
}
