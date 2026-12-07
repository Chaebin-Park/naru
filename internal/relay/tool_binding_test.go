package relay_test

import (
	"bytes"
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

func TestToolArtifactBindingRelay(t *testing.T) {
	for _, mode := range []string{"tools_only", "combined"} {
		t.Run(mode, func(t *testing.T) {
			for _, operation := range []string{"request_pending", "request_accepted", "submit_before_copy", "submit_after_copy"} {
				t.Run(operation, func(t *testing.T) {
					f := &relayFixture{root: t.TempDir(), now: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)}
					relayWrite(t, filepath.Join(f.root, ".naru/config.yaml"), []byte(relayConfig))
					relayWrite(t, filepath.Join(f.root, "data/target.txt"), []byte("public source"))
					if err := os.Symlink(filepath.FromSlash("data/target.txt"), filepath.Join(f.root, "input.txt")); err != nil {
						t.Fatalf("required real file symlink (NARU_SYMLINK_ACCEPTANCE=%s): %v", os.Getenv("NARU_SYMLINK_ACCEPTANCE"), err)
					}
					relayWrite(t, filepath.Join(f.root, "tools/artifact"), []byte("artifact"))
					binding := "{version: 1, tools: [{path: tools/artifact}]}"
					if mode == "combined" {
						binding = "{version: 1, symlinks: in-root-files, tools: [{path: tools/artifact}]}"
					}
					var err error
					f.packet, err = relay.New(f.root, "remote", f.options())
					if err != nil {
						t.Fatal(err)
					}
					path, _ := f.submission(t)
					if operation == "request_accepted" {
						if _, err := f.submit(path); err != nil {
							t.Fatal(err)
						}
						cfg, err := config.Load(f.root)
						if err != nil {
							t.Fatal(err)
						}
						if rep, err := status.EvaluateAt(f.root, cfg, "code", f.now.Add(4*time.Second)); err != nil || !rep.Satisfied {
							t.Fatalf("real unbound relay was not accepted: %+v %v", rep, err)
						}
					}
					before := f.authority(t)
					packetPath := filepath.Join(f.root, ".naru/relay/packets", f.packet.PacketID+".json")
					packetBefore := relayRead(t, packetPath)
					bindNow := func() {
						relayWrite(t, filepath.Join(f.root, ".naru/config.yaml"), []byte(relayConfig+"    bind: "+binding+"\n"))
						// Admission must precede artifact inspection, even when it is missing.
						if err := os.Remove(filepath.Join(f.root, "tools/artifact")); err != nil {
							t.Fatal(err)
						}
					}
					pattern := filepath.Join(f.root, ".naru/relay/artifacts", f.packet.PacketID, "*", "execution.log")
					copied := false
					if operation != "submit_after_copy" {
						bindNow()
					}
					if strings.HasPrefix(operation, "request_") {
						_, err = relay.New(f.root, "remote", f.options())
						if !errors.Is(err, relay.ErrInvalid) {
							t.Fatalf("request refusal: %v", err)
						}
					} else {
						var record receipt.RelayRecord
						record, err = relay.Submit(f.root, f.packet.PacketID, path, relay.SubmitOptions{Now: func() time.Time {
							attempts, globErr := filepath.Glob(pattern)
							if globErr != nil {
								t.Fatal(globErr)
							}
							if operation == "submit_after_copy" && len(attempts) == 1 && !copied {
								copied = true
								bindNow()
							}
							return f.now.Add(3 * time.Second)
						}})
						if !errors.Is(err, relay.ErrNotReady) || record.Phase != receipt.PhasePending || record.Acceptance != nil {
							t.Fatalf("bound submission accepted: %+v %v", record, err)
						}
					}
					if !errors.Is(err, observation.ErrRelayContext) {
						t.Fatalf("tool binding admission did not precede observation: %v", err)
					}
					if operation == "submit_after_copy" && !copied {
						t.Fatal("declaration transition did not occur after copying")
					}
					if operation == "submit_before_copy" {
						if attempts, err := filepath.Glob(pattern); err != nil || len(attempts) != 0 {
							t.Fatalf("bound submission copied artifacts: %v %v", attempts, err)
						}
					}
					unchangedAuthority(t, f, before)
					packets, err := os.ReadDir(filepath.Dir(packetPath))
					if err != nil || len(packets) != 1 || packets[0].Name() != f.packet.PacketID+".json" || !bytes.Equal(packetBefore, relayRead(t, packetPath)) {
						t.Fatalf("refusal exported or replaced packet: %v %v", packets, err)
					}
					cfg, err := config.Load(f.root)
					if err != nil {
						t.Fatal(err)
					}
					rep, err := status.EvaluateAt(f.root, cfg, "code", f.now.Add(4*time.Second))
					if err != nil || rep.Satisfied || len(rep.Checks) != 1 || rep.Checks[0].Reason != "relay_context_unsupported" || rep.Checks[0].State != status.Incompatible {
						t.Fatalf("pending/accepted status bypassed tool binding admission: %+v %v", rep, err)
					}
					unchangedAuthority(t, f, before)
					if d, err := observation.Check(filepath.Join(f.root, "missing"), cfg, "remote", observation.Relay, nil); !errors.Is(err, observation.ErrRelayContext) || d != (fileset.Digest{}) {
						t.Fatalf("relay observed bound inputs before refusal: %+v %v", d, err)
					}
					if _, err := os.Stat(filepath.Join(f.root, "must-not-run")); !errors.Is(err, os.ErrNotExist) {
						t.Fatal("relay launched a local command")
					}
				})
			}

		})
	}
}
