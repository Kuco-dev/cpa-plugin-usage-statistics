//go:build !windows

package main

import (
	"fmt"
	"os"
	"syscall"
)

// sysFileIdentity returns "dev:inode" on unix-like systems.
func sysFileIdentity(info os.FileInfo) string {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("dev:%d:ino:%d", stat.Dev, stat.Ino)
	}
	return ""
}
