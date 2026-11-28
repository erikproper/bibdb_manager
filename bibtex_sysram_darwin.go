//go:build darwin

/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_sysram
 *   - bibtex_sysram_darwin
 *
 * Provides systemTotalRAM() for macOS using hw.memsize.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 28.11.2026
 *
 */

package main

import "golang.org/x/sys/unix"

// systemTotalRAM returns the physical RAM in bytes (hw.memsize, 64 bits). It read
// hw.physmem before, a uint32: 3.7 GB on a 16 GB Mac, so the service, holding more
// than 2.6 GB after a large job, loaded without the entry cache (Erik, 2026-11-28).
func systemTotalRAM() uint64 {
	n, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return 0
	}
	return n
}
