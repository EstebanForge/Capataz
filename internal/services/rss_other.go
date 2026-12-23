//go:build !linux

package services

// ProcessRSSKB reports false on platforms without procfs VmRSS support.
func ProcessRSSKB(int) (int64, bool) {
	return 0, false
}
