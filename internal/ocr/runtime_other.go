//go:build !windows

package ocr

import (
	"errors"
	"io/fs"
)

func isPermissionError(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrExist)
}
