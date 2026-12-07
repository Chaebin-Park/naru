package fileset

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestToolArtifactBindingBudget(t *testing.T) {
	t.Run("sparse_file", func(t *testing.T) {
		for _, role := range []string{"selected", "tool", "target"} {
			root := toolFixture(t)
			symlinkSparse(t, root, "large", symlinkFileLimit+1)
			include, paths, links := []string{"input.txt"}, []string{"tools/checker"}, false
			switch role {
			case "selected":
				include = []string{"large"}
			case "tool":
				paths = []string{"large"}
			case "target":
				toolLink(t, root, "link", "large")
				include, links = []string{"link"}, true
			}
			toolRefused(t, root, include, nil, paths, links, string(bindingLimit))
		}
	})
	t.Run("sparse_total", func(t *testing.T) {
		root := toolFixture(t)
		symlinkSparse(t, root, "a", symlinkFileLimit)
		symlinkSparse(t, root, "b", symlinkFileLimit)
		write(t, root, "tools/checker", "")
		// Exact aggregate metadata fits: acquisition reaches open. No 512 MiB
		// content allocation/read is needed to prove preflight arithmetic.
		opens := 0
		d, err := computeToolFiles(root, []string{"a", "b"}, nil, "", []string{"tools/checker"}, false, func(string) (symlinkContent, error) {
			opens++
			return nil, errors.New("EXPECTED_AFTER_PREFLIGHT")
		})
		if d != (Digest{}) || BindingReason(err) != string(bindingUnreadable) || opens != 1 {
			t.Fatalf("exact metadata boundary did not reach open: %+v %v %d", d, err, opens)
		}
		write(t, root, "tools/checker", "x")
		toolRefused(t, root, []string{"a", "b"}, nil, []string{"tools/checker"}, false, string(bindingLimit))
	})
	t.Run("overlap_preflight", func(t *testing.T) {
		root := toolFixture(t)
		symlinkSparse(t, root, "large", symlinkFileLimit)
		// Selected + declared consumes 512 MiB, plus the independent input.
		toolRefused(t, root, []string{"input.txt", "large"}, nil, []string{"large"}, false, string(bindingLimit))
		root = toolFixture(t)
		symlinkSparse(t, root, "large", symlinkTotalLimit/3+1)
		toolLink(t, root, "link", "large")
		toolRefused(t, root, []string{"large", "link"}, nil, []string{"large"}, true, string(bindingLimit))
	})
	t.Run("triple_role", func(t *testing.T) {
		root := toolFixture(t)
		toolLink(t, root, "link", "tools/checker")
		for attempt := 0; attempt < 2; attempt++ {
			var opens []string
			d, err := computeToolFiles(root, []string{"link", "tools/checker"}, nil, "", []string{"tools/checker"}, true, func(path string) (symlinkContent, error) {
				opens = append(opens, filepath.Base(path))
				return openSymlinkContent(path)
			})
			if err != nil || d.FileCount != 2 || !reflect.DeepEqual(opens, []string{"checker", "checker", "checker"}) {
				t.Fatalf("three fresh acquisitions per observation: %+v %v %v", d, err, opens)
			}
		}
	})
	t.Run("stream_limits", func(t *testing.T) {
		// Exhaustive small boundaries exercise production's limit-plus-one
		// reader without allocating a per-file/observation-sized byte slice.
		testSymlinkStreamLimits(t)
		root := toolFixture(t)
		info, err := os.Stat(filepath.Join(root, "tools/checker"))
		if err != nil {
			t.Fatal(err)
		}
		for _, size := range []int64{-1, symlinkFileLimit + 1} {
			f := &symlinkFaultContent{info: toolSizeInfo{FileInfo: info, size: size}, reader: strings.NewReader("x")}
			d, err := computeToolFiles(root, []string{"absent"}, nil, "", []string{"tools/checker"}, false, func(string) (symlinkContent, error) { return f, nil })
			want := string(bindingLimit)
			if size < 0 {
				want = string(bindingUnreadable)
			}
			if d != (Digest{}) || BindingReason(err) != want || f.reads != 0 || f.closed != 1 {
				t.Fatalf("handle size rejection: %+v %v reads=%d closed=%d", d, err, f.reads, f.closed)
			}
		}
		t.Run("shared_sections", testToolSharedStreamBudget)
	})
	t.Run("handle_faults", testToolHandleFaults)
	t.Run("link_limit", func(t *testing.T) {
		root := toolFixture(t)
		for i := 0; i < symlinkCountLimit; i++ {
			toolLink(t, root, fmt.Sprintf("link-%03d", i), "tools/checker")
		}
		for _, links := range []bool{false, true} {
			if d := toolDigest(t, root, []string{"link-*"}, []string{"tools/checker"}, links); d.FileCount != symlinkCountLimit {
				t.Fatalf("exact link bound: %+v", d)
			}
		}
		toolLink(t, root, "link-256", "tools/checker")
		for _, links := range []bool{false, true} {
			toolRefused(t, root, []string{"link-*"}, nil, []string{"tools/checker"}, links, string(bindingLimit))
		}
	})
	t.Run("path_limit", func(t *testing.T) {
		root := toolFixture(t)
		for _, name := range []string{strings.Repeat("a", 1025), strings.Repeat("a/", 128) + "a"} {
			toolRefused(t, root, []string{"input.txt"}, nil, []string{name}, false, string(bindingLimit))
		}
		deep := strings.Repeat("a/", 128) + "input.txt"
		write(t, root, deep, "not read")
		toolRefused(t, root, []string{deep}, nil, []string{"tools/checker"}, false, string(bindingLimit))
	})
}

type toolSizeInfo struct {
	fs.FileInfo
	size int64
}

func (f toolSizeInfo) Size() int64 { return f.size }

// A bounded zero stream uses the reader's small buffer, not a huge fixture.
type toolZeroReader struct{}

func (toolZeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func testToolSharedStreamBudget(t *testing.T) {
	root := toolFixture(t)
	write(t, root, "a", "a")
	write(t, root, "b", "b")
	info, err := os.Stat(filepath.Join(root, "a"))
	if err != nil {
		t.Fatal(err)
	}
	// Metadata is deliberately smaller than the stream. This exercises the
	// real aggregate reader across the selected/tool section boundary.
	var handles []*symlinkFaultContent
	d, err := computeToolFiles(root, []string{"a", "b"}, nil, "", []string{"tools/checker"}, false, func(path string) (symlinkContent, error) {
		r := io.LimitReader(toolZeroReader{}, symlinkFileLimit)
		if filepath.Base(path) == "checker" {
			r = strings.NewReader("x")
		}
		f := &symlinkFaultContent{info: toolSizeInfo{FileInfo: info, size: 0}, reader: r}
		handles = append(handles, f)
		return f, nil
	})
	if d != (Digest{}) || BindingReason(err) != string(bindingLimit) || len(handles) != 3 {
		t.Fatalf("shared stream budget reset or stale size trusted: %+v %v handles=%d", d, err, len(handles))
	}
	for _, f := range handles {
		if f.closed != 1 || f.reads == 0 {
			t.Fatalf("acquisition not read/closed: %+v", f)
		}
	}
}

func testToolHandleFaults(t *testing.T) {
	root := toolFixture(t)
	info, err := os.Stat(filepath.Join(root, "input.txt"))
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"selected", "target", "tool"} {
		t.Run(role, func(t *testing.T) {
			for _, kind := range []string{"open", "stat", "nil_stat", "type", "read", "close"} {
				t.Run(kind, func(t *testing.T) {
					root := toolFixture(t)
					include, links, faultName := []string{"input.txt"}, false, "input.txt"
					switch role {
					case "tool":
						faultName = "checker"
					case "target":
						toolLink(t, root, "link", "input.txt")
						include, links = []string{"link"}, true
					}
					f := &symlinkFaultContent{info: info, reader: strings.NewReader("content")}
					want := string(bindingUnreadable)
					switch kind {
					case "stat":
						f.statErr = errors.New("PRIVATE_STAT_ERROR")
					case "nil_stat":
						f.info = nil
					case "type":
						f.info, want = dir, string(bindingRejected)
					case "read":
						f.reader = symlinkReadFailure{}
					case "close":
						f.closeErr = errors.New("PRIVATE_CLOSE_ERROR")
					}
					d, err := computeToolFiles(root, include, nil, "", []string{"tools/checker"}, links, func(path string) (symlinkContent, error) {
						if filepath.Base(path) != faultName {
							return openSymlinkContent(path)
						}
						if kind == "open" {
							return nil, errors.New("PRIVATE_OPEN_ERROR")
						}
						return f, nil
					})
					if d != (Digest{}) || BindingReason(err) != want || err.Error() != want || errors.Unwrap(err) != nil {
						t.Fatalf("unsafe failure: %+v %v", d, err)
					}
					if kind != "open" && f.closed != 1 {
						t.Fatalf("unclosed fault handle: %d", f.closed)
					}
					if (kind == "stat" || kind == "nil_stat" || kind == "type") && f.reads != 0 {
						t.Fatal("content read before handle validation")
					}
				})
			}
		})
	}
}
