//go:build !darwin && !linux

package maintenance

func FreeSpace(string) *uint64 { return nil }
