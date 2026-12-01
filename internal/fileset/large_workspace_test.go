package fileset

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkLargeWorkspaceStages isolates listing from per-entry content and
// metadata reads. These in-process means are not additive CLI wall samples.
func BenchmarkLargeWorkspaceStages(b *testing.B) {
	root := b.TempDir()
	const count, total = 10000, 100 * 1024 * 1024
	paths := make([]string, count)
	for i := range paths {
		paths[i] = filepath.Join(root, fmt.Sprintf("%05d.txt", i))
		size := total / count
		if i < total%count {
			size++
		}
		// #nosec G703 -- Numeric names under the benchmark-owned temporary root.
		if err := os.WriteFile(paths[i], bytes.Repeat([]byte{'a'}, size), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("listing", func(b *testing.B) {
		b.ReportAllocs()
		b.ReportMetric(count, "files/op")
		for i := 0; i < b.N; i++ {
			files, source, err := List(root)
			if err != nil || len(files) != count || source != SourceWalk {
				b.Fatalf("listing: %d %s %v", len(files), source, err)
			}
		}
	})
	b.Run("content-and-metadata", func(b *testing.B) {
		b.ReportAllocs()
		b.ReportMetric(count, "files/op")
		b.SetBytes(total)
		for i := 0; i < b.N; i++ {
			for _, path := range paths {
				if _, err := entrySum(path); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}
