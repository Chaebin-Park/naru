//go:build windows && amd64

package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestWindowsOwnershipPublicationRead(t *testing.T) {
	root := t.TempDir()
	want := ownershipIdentity{Role: "root", PID: 123, Deadline: time.Now().Add(time.Minute).UnixNano()}
	ownershipCheck(t, ownershipWriteIdentity(root, want))
	path := filepath.Join(root, "root.json")
	read := func() ([]byte, error) {
		return os.ReadFile(path) // #nosec G304 G703 -- Fixed identity file in this test-owned temporary directory.
	}
	nativePath, err := syscall.UTF16PtrFromString(path)
	ownershipCheck(t, err)
	// A real exclusive handle deterministically recreates the publication race.
	h, err := syscall.CreateFile(nativePath, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	ownershipCheck(t, err)
	closed := false
	t.Cleanup(func() {
		if !closed {
			ownershipCheck(t, syscall.CloseHandle(h))
		}
	})
	var held syscall.ByHandleFileInformation
	ownershipCheck(t, syscall.GetFileInformationByHandle(h, &held))
	t.Logf("exclusive handle=%#x volume=%#x index=%#x:%#x", h, held.VolumeSerialNumber, held.FileIndexHigh, held.FileIndexLow)
	calls := 0
	_, err = ownershipReadIdentity(func() ([]byte, error) {
		calls++
		data, readErr := read()
		t.Logf("locked read: calls=%d closed=%t bytes=%d error=%T %v", calls, closed, len(data), readErr, readErr)
		if readErr == nil {
			// Retain native file identity if an open unexpectedly bypasses sharing.
			probe, probeErr := syscall.CreateFile(nativePath, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
			t.Logf("direct read open: handle=%#x error=%T %v", probe, probeErr, probeErr)
			if probeErr == nil {
				var reopened syscall.ByHandleFileInformation
				infoErr := syscall.GetFileInformationByHandle(probe, &reopened)
				closeErr := syscall.CloseHandle(probe)
				t.Logf("reopened volume=%#x index=%#x:%#x info_error=%v close_error=%v", reopened.VolumeSerialNumber, reopened.FileIndexHigh, reopened.FileIndexLow, infoErr, closeErr)
				ownershipCheck(t, errors.Join(infoErr, closeErr))
			}
		}
		return data, readErr
	}, time.Now())
	if !errors.Is(err, syscall.Errno(32)) || calls != 1 {
		t.Fatalf("sharing must preserve the original deadline: calls=%d error=%v", calls, err)
	}
	calls = 0
	got, err := ownershipReadIdentity(func() ([]byte, error) {
		calls++
		data, readErr := read()
		if calls == 1 {
			if !errors.Is(readErr, syscall.Errno(32)) {
				t.Fatalf("exclusive handle did not reproduce sharing violation: %v", readErr)
			}
			ownershipCheck(t, syscall.CloseHandle(h))
			closed = true
		}
		return data, readErr
	}, time.Now().Add(ownershipObserve))
	if err != nil || calls != 2 || got != want {
		t.Fatalf("identity after sharing release: calls=%d got=%+v error=%v", calls, got, err)
	}
	calls = 0
	_, err = ownershipReadIdentity(func() ([]byte, error) {
		calls++
		return nil, &os.PathError{Op: "open", Path: path, Err: syscall.ERROR_ACCESS_DENIED}
	}, time.Now().Add(ownershipObserve))
	if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) || calls != 1 {
		t.Fatalf("permanent error was retried or hidden: calls=%d error=%v", calls, err)
	}
	write(t, root, "root.json", "{")
	calls = 0
	_, err = ownershipReadIdentity(func() ([]byte, error) { calls++; return read() }, time.Now().Add(ownershipObserve))
	var syntax *json.SyntaxError
	if !errors.As(err, &syntax) || calls != 1 {
		t.Fatalf("malformed identity was retried or hidden: calls=%d error=%v", calls, err)
	}
}
