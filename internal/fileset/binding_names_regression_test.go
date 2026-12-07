package fileset

import "testing"

func TestSymlinkBindingOrdinaryDevicePrefix(t *testing.T) {
	// A combination of device-name prefixes is not itself a DOS device name.
	root := t.TempDir()
	write(t, root, "COMLPT1.txt", "ordinary input")
	d, err := ComputeSymlinkFiles(root, []string{"COMLPT1.txt"}, nil, "")
	if err != nil || d.FileCount != 1 {
		t.Fatalf("ordinary filename rejected: %+v %v", d, err)
	}
}
