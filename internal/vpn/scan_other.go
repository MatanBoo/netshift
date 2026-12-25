//go:build !linux

package vpn

func DefaultScanner() Scanner { return EmptyScanner{} }

func DefaultTable() Table { return &MemoryTable{} }
