//go:build !linux

package sysinfo

func Collect() (*Status, error) {
	return &Status{}, nil
}
