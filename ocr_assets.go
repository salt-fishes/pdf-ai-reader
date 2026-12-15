package main

import (
	"embed"
	"io/fs"
)

// The tiny PP-OCRv6 model ships inside the executable. Small and medium are
// downloaded on demand into the user data folder.
//
//go:embed resources/ocr-models/ppocrv6/det.onnx resources/ocr-models/ppocrv6/rec.onnx resources/ocr-models/ppocrv6/dict.txt
var ocrBundledFS embed.FS

func bundledOcrModels() fs.FS {
	sub, err := fs.Sub(ocrBundledFS, "resources/ocr-models")
	if err != nil {
		return nil
	}
	return sub
}
