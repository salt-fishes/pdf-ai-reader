package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// maxPDFBytes is the largest PDF read from disk into memory for the reader.
const maxPDFBytes = 128 * 1024 * 1024

// DesktopPdfPayload carries a PDF opened from the shell into the page. Bytes
// cross the MyGo bridge as a base64 string because []byte maps to string.
type DesktopPdfPayload struct {
	Name  string `json:"name"`
	Bytes []byte `json:"bytes"`
}

// readPdfPayload validates path and reads the PDF bytes.
func readPdfPayload(file string) (DesktopPdfPayload, error) {
	abs, err := filepath.Abs(strings.TrimSpace(file))
	if err != nil {
		abs = file
	}
	if !strings.HasSuffix(strings.ToLower(abs), ".pdf") {
		return DesktopPdfPayload{}, errors.New("只能打开 PDF 文件。")
	}
	info, err := os.Stat(abs)
	if err != nil {
		return DesktopPdfPayload{}, errors.New("PDF 文件不存在或无法读取。")
	}
	if !info.Mode().IsRegular() {
		return DesktopPdfPayload{}, errors.New("所选路径不是文件。")
	}
	if info.Size() <= 0 {
		return DesktopPdfPayload{}, errors.New("PDF 文件为空。")
	}
	if info.Size() > maxPDFBytes {
		return DesktopPdfPayload{}, fmt.Errorf("PDF 超过 %dMB，暂不支持。", maxPDFBytes/1024/1024)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return DesktopPdfPayload{}, errors.New("PDF 文件不存在或无法读取。")
	}
	return DesktopPdfPayload{Name: filepath.Base(abs), Bytes: data}, nil
}
