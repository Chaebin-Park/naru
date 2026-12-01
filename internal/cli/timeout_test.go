package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/fileset"
	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/runlock"
)

func TestTimeoutDefinitionInvalidatesLocalReceipt(t *testing.T) {
	root := newProject(t, false)
	base := strings.Replace(projectConfig, "run: grep", "timeout: 30s\n    run: grep", 1)
	write(t, root, ".naru/config.yaml", base)
	write(t, root, "src/value.txt", "ok")
	if r := run(t, root, "", "check"); r.code != 0 {
		t.Fatalf("initial check: %+v", r)
	}
	write(t, root, ".naru/config.yaml", strings.Replace(base, "30s", "30000ms", 1))
	if r := run(t, root, "", "status"); r.code != 0 {
		t.Fatalf("equivalent duration became stale: %+v", r)
	}
	write(t, root, ".naru/config.yaml", strings.Replace(base, "30s", "31s", 1))
	assertStale := func() {
		t.Helper()
		if r := run(t, root, "", "status", "--json"); r.code != 1 || !strings.Contains(r.stdout, `"state":"stale"`) && !strings.Contains(r.stdout, `"state": "stale"`) {
			t.Fatalf("timeout definition change accepted: %+v", r)
		}
		if r := run(t, root, stopPayload(root), "gate", "stop"); r.code != 2 {
			t.Fatalf("stale Stop: %+v", r)
		}
		if r := run(t, root, "", "gate", "pre-push"); r.code != 1 {
			t.Fatalf("stale pre-push: %+v", r)
		}
	}
	assertStale()
	if r := run(t, root, "", "check"); r.code != 0 {
		t.Fatalf("refresh: %+v", r)
	}
	if r := run(t, root, stopPayload(root), "gate", "stop"); r.code != 0 {
		t.Fatalf("refreshed Stop: %+v", r)
	}
	// A valid schema-2 record made with the previous definition remains readable
	// but cannot pass under the new contract. Only this synthetic fixture is changed.
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	ch := cfg.Checks["has-ok"]
	old, err := json.Marshal(struct {
		Run     string   `json:"run"`
		Workdir string   `json:"workdir"`
		Inputs  []string `json:"inputs"`
		Exclude []string `json:"exclude"`
	}{ch.Run, ch.Workdir, ch.Inputs, cfg.Exclude})
	if err != nil {
		t.Fatal(err)
	}
	d, err := fileset.Compute(root, ch.Inputs, cfg.Exclude, string(old))
	if err != nil {
		t.Fatal(err)
	}
	lock, err := runlock.Acquire(root, "has-ok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Close() })
	s := receipt.NewStateStore(root)
	record, err := s.Current("has-ok")
	if err != nil || record == nil || record.Inputs.After == nil {
		t.Fatalf("fixture receipt: %+v %v", record, err)
	}
	record.Inputs.Before.Hash, record.Inputs.After.Hash = d.Hash, d.Hash
	if err := s.Put(*record); err != nil {
		t.Fatal(err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	assertStale()
}
