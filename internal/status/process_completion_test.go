package status

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/runner"
)

func TestProcessCompletionStatus(t *testing.T) {
	for _, bound := range []bool{false, true} {
		name := "unbound"
		if bound {
			name = "public_context"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, ".naru"), 0700); err != nil {
				t.Fatal(err)
			}
			data := "version: 1\ndefault_mode: m\nmodes: {m: [c]}\nchecks:\n  c:\n    run: 'true'\n    inputs: [in.txt]\n"
			if bound {
				t.Setenv("BUILD_MODE", "dev")
				data += "    bind: {version: 1, env: [{name: BUILD_MODE, mode: public-value, values: [dev], allow_absent: false}]}\n"
			}
			for path, content := range map[string]string{".naru/config.yaml": data, "in.txt": "input"} {
				if err := os.WriteFile(filepath.Join(root, path), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := config.Load(root)
			if err != nil {
				t.Fatal(err)
			}
			out, err := runner.Run(root, cfg, "c", runner.Options{Context: context.Background()})
			if err != nil {
				t.Fatal(err)
			}
			r := *out.Record
			reason := "process_incomplete"
			r.Inputs.Validity, r.Inputs.After, r.Inputs.Reason = receipt.InputsUnreadable, nil, &reason
			if err := receipt.NewStateStore(root).Put(r); err != nil {
				t.Fatal(err)
			}
			rep, err := EvaluateState(root, cfg, "m")
			if err != nil || rep.Satisfied || len(rep.Checks) != 1 || rep.Checks[0].State != InputError || rep.Checks[0].Reason != reason || rep.Checks[0].CurrentHash != r.Inputs.Before.Hash {
				t.Fatalf("incomplete pass/0 became verified: %+v %v", rep, err)
			}
		})
	}
}
