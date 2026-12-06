//go:build windows

package awake

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Running returns the file names of the programs that run.
func Running() []string {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	var out []string
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		out = append(out, windows.UTF16ToString(pe.ExeFile[:]))
	}
	return out
}
