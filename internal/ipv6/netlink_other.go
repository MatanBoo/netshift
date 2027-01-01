//go:build !linux

package ipv6

func defaultTable() Table { return MemoryTable{} }

func tableIsLive(Table) bool { return false }
