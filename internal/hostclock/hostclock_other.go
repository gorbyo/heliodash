//go:build !linux

package hostclock

func read() (Status, error) { return Status{}, nil }
