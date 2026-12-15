//go:build !windows

package ort

import "errors"

func loadLibrary(string) (uintptr, error) {
	return 0, errors.New("ONNX Runtime 仅支持 Windows")
}

func freeLibrary(uintptr) error { return nil }

func procAddress(uintptr, string) (uintptr, error) {
	return 0, errors.New("ONNX Runtime 仅支持 Windows")
}

func bytePtr(s string) (*byte, error) { return nil, errors.New("unsupported") }

func utf16Ptr(s string) (*uint16, error) { return nil, errors.New("unsupported") }
