//go:build linux

package services

import (
	"fmt"
	"os"
)

// ProcessRSSKB reads VmRSS from procfs for pid.
func ProcessRSSKB(pid int) (int64, bool) {
	if pid <= 0 {
		return 0, false
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0, false
	}
	return parseVmRSSKB(string(data))
}
