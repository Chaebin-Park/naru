package fileset

import (
	"io/fs"
	"syscall"
)

func symlinkPlain(info fs.FileInfo, kind fs.FileMode) bool {
	if info == nil || info.Mode().Type() != kind {
		return false
	}
	// FileMode alone permits DEDUP files and, under winsymlink=0, some
	// redirecting directories. Raw attributes are independent of that setting.
	attributes, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && attributes != nil && attributes.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0
}
