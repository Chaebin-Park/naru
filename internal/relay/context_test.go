package relay_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/fileset"
	"github.com/Chaebin-Park/naru/internal/observation"
	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/relay"
	"github.com/Chaebin-Park/naru/internal/status"
)

func TestContextBindingRelayAdmission(t *testing.T) {
	for _, bind := range []string{`{version: 1, platform: [os]}`, `{version: 1, env: [{name: BUILD_MODE, mode: public-value, values: [dev], allow_absent: false}]}`} {
		for _, operation := range []string{"new_pending", "new_accepted", "submit_before_copy", "submit_after_copy"} {
			t.Run(operation+"/"+bind, func(t *testing.T) {
				f := freshRelay(t) // Unbound request works despite unavailable local tools.
				path, _ := f.submission(t)
				if operation == "new_accepted" {
					if _, err := f.submit(path); err != nil {
						t.Fatal(err)
					}
					cfg, err := config.Load(f.root)
					if err != nil {
						t.Fatal(err)
					}
					rep, err := status.EvaluateAt(f.root, cfg, "code", f.now.Add(4*time.Second))
					if err != nil || !rep.Satisfied {
						t.Fatalf("unbound relay used local prerequisites: %+v %v", rep, err)
					}
				}
				before := f.authority(t)
				packets, err := os.ReadDir(filepath.Join(f.root, ".naru/relay/packets"))
				if err != nil {
					t.Fatal(err)
				}
				bindNow := func() {
					relayWrite(t, filepath.Join(f.root, ".naru/config.yaml"), []byte(relayConfig+"    bind: "+bind+"\n"))
				}
				t.Setenv("BUILD_MODE", "REJECTED-RELAY-CANARY")
				pattern := filepath.Join(f.root, ".naru/relay/artifacts", f.packet.PacketID, "*", "execution.log")
				copied := false
				if operation != "submit_after_copy" {
					bindNow()
				}
				if strings.HasPrefix(operation, "new_") {
					// Admission must precede files and context, as well as packet publication.
					if err := os.Remove(filepath.Join(f.root, "input.txt")); err != nil {
						t.Fatal(err)
					}
					_, err = relay.New(f.root, "remote", f.options())
					if !errors.Is(err, relay.ErrInvalid) {
						t.Fatalf("request code: %v", err)
					}
				} else {
					var record receipt.RelayRecord
					record, err = relay.Submit(f.root, f.packet.PacketID, path, relay.SubmitOptions{Now: func() time.Time {
						attempts, e := filepath.Glob(pattern)
						if e != nil {
							t.Fatal(e)
						}
						if operation == "submit_after_copy" && len(attempts) == 1 && !copied {
							copied = true
							bindNow()
						}
						return f.now.Add(3 * time.Second)
					}})
					if !errors.Is(err, relay.ErrNotReady) || record.Phase != receipt.PhasePending || record.Acceptance != nil {
						t.Fatalf("submission accepted: %+v %v", record, err)
					}
				}
				if !errors.Is(err, observation.ErrRelayContext) || strings.Contains(err.Error(), "REJECTED-RELAY-CANARY") {
					t.Fatalf("late/unsafe admission: %v", err)
				}
				if operation == "submit_after_copy" && !copied {
					t.Fatal("post-copy admission not reached")
				}
				if operation == "submit_before_copy" {
					attempts, e := filepath.Glob(pattern)
					if e != nil || len(attempts) != 0 {
						t.Fatal("copied artifacts before admission")
					}
				}
				unchangedAuthority(t, f, before)
				after, err := os.ReadDir(filepath.Join(f.root, ".naru/relay/packets"))
				if err != nil || len(after) != len(packets) {
					t.Fatal("bound request exported packet")
				}
				cfg, err := config.Load(f.root)
				if err != nil {
					t.Fatal(err)
				}
				rep, err := status.EvaluateAt(f.root, cfg, "code", f.now.Add(4*time.Second))
				if err != nil || rep.Satisfied || rep.Checks[0].Reason != "relay_context_unsupported" || rep.Checks[0].State != status.Incompatible {
					t.Fatalf("pending/accepted status bypassed admission: %+v %v", rep, err)
				}
				d, err := observation.Check(filepath.Join(f.root, "missing"), cfg, "remote", observation.Relay, nil)
				if !errors.Is(err, observation.ErrRelayContext) || d != (fileset.Digest{}) {
					t.Fatalf("direct Relay capture occurred: %+v %v", d, err)
				}
				if _, err := os.Stat(filepath.Join(f.root, "must-not-run")); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("relay launched local command")
				}
			})
		}
	}
}
