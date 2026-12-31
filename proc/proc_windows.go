// Package proc asks about other processes, which every system answers its own way.
package proc

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Alive reports whether the process runs.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(process)
	// The ID of an ended process stays while someone has it open.
	state, err := windows.WaitForSingleObject(process, 0)
	return err == nil && state == uint32(windows.WAIT_TIMEOUT)
}

// HideWindow keeps a console window from showing up for a command.
func HideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

// HoldsOpen reports whether another process has the file or folder open: then it
// cannot be opened for oneself alone. This process reads the files it asks about
// too, but never for long.
func HoldsOpen(path string) bool {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	for tries := 5; ; tries-- {
		file, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err == nil {
			_ = windows.CloseHandle(file)
			return false
		}
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return false
		}
		if tries == 0 {
			return true
		}
		time.Sleep(40 * time.Millisecond)
	}
}

// List returns every process there is. The age of one that cannot be asked, as
// of another user's, is zero.
func List() ([]Process, error) {
	table, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(table)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	var all []Process
	for err = windows.Process32First(table, &entry); err == nil; err = windows.Process32Next(table, &entry) {
		all = append(all, Process{
			ID: int(entry.ProcessID), Parent: int(entry.ParentProcessID), Age: age(entry.ProcessID),
			Command: windows.UTF16ToString(entry.ExeFile[:]),
		})
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return all, nil
}

func age(pid uint32) time.Duration {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(process)
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(process, &created, &exited, &kernel, &user) != nil {
		return 0
	}
	return time.Since(time.Unix(0, created.Nanoseconds()))
}
