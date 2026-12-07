//go:build !windows

package fileset

import "io/fs"

func symlinkPlain(info fs.FileInfo, kind fs.FileMode) bool {
	return info != nil && info.Mode().Type() == kind
}
