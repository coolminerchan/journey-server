//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")

func configureLoloProcess(cmd *exec.Cmd) error {
	var pid uint32
	count, _, _ := kernel.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&pid)), 1)
	if count == 0 {
		ok, _, err := kernel.NewProc("AllocConsole").Call()
		if ok == 0 {
			return fmt.Errorf("allocate private Windows console: %w", err)
		}
		window, _, _ := kernel.NewProc("GetConsoleWindow").Call()
		if window != 0 {
			syscall.NewLazyDLL("user32.dll").NewProc("ShowWindow").Call(window, 0)
		}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP, HideWindow: true}
	return nil
}

func interruptLolo(cmd *exec.Cmd) error {
	const ctrlBreakEvent = 1
	generateEvent := kernel.NewProc("GenerateConsoleCtrlEvent")
	ok, _, err := generateEvent.Call(ctrlBreakEvent, uintptr(cmd.Process.Pid))
	if ok == 0 {
		return fmt.Errorf("send CTRL_BREAK_EVENT: %w", err)
	}
	return nil
}
