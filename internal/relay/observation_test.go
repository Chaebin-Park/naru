package relay_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chaebin-Park/naru/internal/fileset"
	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/relay"
)

func TestObservationFailures(t *testing.T) {
	for _, operation := range []string{"request", "submit_before_copy", "submit_after_copy"} {
		t.Run(operation, func(t *testing.T) {
			f := freshRelay(t) // Declares unavailable local tools and a fixed OS.
			for _, args := range [][]string{{"init", "-q"}, {"add", "--", "input.txt"}} {
				cmd := exec.Command("git", args...) // #nosec G204 -- Fixed Git fixture commands.
				cmd.Dir = f.root
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v: %s", args, err, out)
				}
			}
			if _, source, err := fileset.List(f.root); err != nil || source != fileset.SourceGit {
				t.Fatalf("fixture did not reach Git listing: %s %v", source, err)
			}
			var err error
			f.packet, err = relay.New(f.root, "remote", f.options())
			if err != nil || f.packet.InputDigest.FileSource != "git" {
				t.Fatalf("Git request without local tools: %+v %v", f.packet, err)
			}
			path, _ := f.submission(t)
			if operation == "request" {
				if _, err := f.submit(path); err != nil {
					t.Fatal(err)
				}
			}
			before := f.authority(t)
			packets, err := os.ReadDir(filepath.Join(f.root, ".naru/relay/packets"))
			if err != nil {
				t.Fatal(err)
			}
			attemptPattern := filepath.Join(f.root, ".naru/relay/artifacts", f.packet.PacketID, "*", "execution.log")
			copied := false
			corrupt := func() { relayWrite(t, filepath.Join(f.root, ".git/index"), []byte("broken")) }
			if operation != "submit_after_copy" {
				corrupt()
			}
			if operation == "request" {
				_, err = relay.New(f.root, "remote", f.options())
			} else {
				var record receipt.RelayRecord
				record, err = relay.Submit(f.root, f.packet.PacketID, path, relay.SubmitOptions{Now: func() time.Time {
					attempts, globErr := filepath.Glob(attemptPattern)
					if globErr != nil {
						t.Fatal(globErr)
					}
					if operation == "submit_after_copy" && !copied && len(attempts) == 1 {
						copied = true
						corrupt()
					}
					return f.now.Add(3 * time.Second)
				}})
				if record.Phase != receipt.PhasePending || record.Acceptance != nil {
					t.Fatalf("observation failure accepted submission: %+v", record)
				}
			}
			if !errors.Is(err, relay.ErrNotReady) || !strings.Contains(err.Error(), "git ls-files failed") {
				t.Fatalf("relay observation branch not reached: %v", err)
			}
			if operation == "submit_after_copy" && !copied {
				t.Fatal("fixture never observed copied artifact before failing listing")
			}
			if operation == "submit_before_copy" {
				attempts, err := filepath.Glob(attemptPattern)
				if err != nil || len(attempts) != 0 {
					t.Fatalf("pre-copy observation failure copied artifacts: %v %v", attempts, err)
				}
			}
			unchangedAuthority(t, f, before)
			after, err := os.ReadDir(filepath.Join(f.root, ".naru/relay/packets"))
			if err != nil || len(after) != len(packets) {
				t.Fatalf("observation failure exported a new packet: %v", err)
			}
			for i := range packets {
				if packets[i].Name() != after[i].Name() {
					t.Fatal("observation failure replaced an exported packet")
				}
			}
			if _, err := os.Stat(filepath.Join(f.root, "must-not-run")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("relay ran local command: %v", err)
			}
		})
	}
}
