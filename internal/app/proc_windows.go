//go:build windows

package app

import "syscall"

func detachSysProcAttr() *syscall.SysProcAttr {
	// DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
	return &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x00000008 | 0x00000200,
	}
}
