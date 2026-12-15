//go:build windows

package ort

import (
	"syscall"

	"golang.org/x/sys/windows"
)

func loadLibrary(path string) (uintptr, error) {
	h, err := windows.LoadLibraryEx(path, 0, windows.LOAD_WITH_ALTERED_SEARCH_PATH)
	if err != nil {
		return 0, err
	}
	return uintptr(h), nil
}

func freeLibrary(handle uintptr) error {
	return windows.FreeLibrary(windows.Handle(handle))
}

func procAddress(handle uintptr, name string) (uintptr, error) {
	return windows.GetProcAddress(windows.Handle(handle), name)
}

func bytePtr(s string) (*byte, error) {
	return syscall.BytePtrFromString(s)
}

func utf16Ptr(s string) (*uint16, error) {
	return syscall.UTF16PtrFromString(s)
}
