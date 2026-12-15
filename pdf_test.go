package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadPdfPayload(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "sample.pdf")
	if err := os.WriteFile(file, []byte("%PDF-1.7\nhello"), 0o644); err != nil {
		t.Fatal(err)
	}
	payload, err := readPdfPayload(file)
	if err != nil {
		t.Fatal(err)
	}
	if payload.Name != "sample.pdf" || !strings.Contains(string(payload.Bytes), "hello") {
		t.Fatalf("payload = %+v", payload)
	}

	text := filepath.Join(dir, "notes.txt")
	_ = os.WriteFile(text, []byte("hello"), 0o644)
	if _, err := readPdfPayload(text); err == nil || !strings.Contains(err.Error(), "只能打开 PDF 文件") {
		t.Fatalf("non-pdf error = %v", err)
	}
	if _, err := readPdfPayload(filepath.Join(dir, "missing.pdf")); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("missing error = %v", err)
	}
	empty := filepath.Join(dir, "empty.pdf")
	_ = os.WriteFile(empty, nil, 0o644)
	if _, err := readPdfPayload(empty); err == nil || !strings.Contains(err.Error(), "为空") {
		t.Fatalf("empty error = %v", err)
	}
	if _, err := readPdfPayload(dir + `\folder.pdf`); err == nil {
		t.Fatal("directory should not be accepted")
	}
	if maxPDFBytes != 128*1024*1024 {
		t.Fatalf("maxPDFBytes = %d", maxPDFBytes)
	}
}
