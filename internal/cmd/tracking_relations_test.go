package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTrackingDependsOnID_CrossRigWrapsExternal(t *testing.T) {
	townRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(townRoot, ".beads"), 0o755); err != nil {
		t.Fatalf("mkdir .beads: %v", err)
	}
	if err := os.WriteFile(filepath.Join(townRoot, ".beads", "routes.jsonl"), []byte("{\"prefix\":\"ag-\",\"path\":\"agentcompany/.beads\"}\n"), 0o644); err != nil {
		t.Fatalf("write routes.jsonl: %v", err)
	}

	got := trackingDependsOnID(townRoot, "ag-95s.1")
	want := "external:ag:ag-95s.1"
	if got != want {
		t.Fatalf("trackingDependsOnID() = %q, want %q", got, want)
	}
}

func TestTrackingDependsOnID_HQStaysLocal(t *testing.T) {
	townRoot := t.TempDir()
	got := trackingDependsOnID(townRoot, "hq-cv-test")
	if got != "hq-cv-test" {
		t.Fatalf("trackingDependsOnID() = %q, want %q", got, "hq-cv-test")
	}
}

// TestAddTrackingRelation_FallbackUsesExternalForm verifies the fallback bd
// invocation receives the external-wrapped target ID for cross-rig refs (gt-8ea).
// Without wrapping, `bd dep add` runs `resolveIDWithRouting` against the local
// HQ store, which can't find the bead and fails with "no issue found matching".
func TestAddTrackingRelation_FallbackUsesExternalForm(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("skipping on windows - shell stubs")
	}

	townRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(townRoot, ".beads"), 0o755); err != nil {
		t.Fatalf("mkdir .beads: %v", err)
	}
	if err := os.WriteFile(filepath.Join(townRoot, ".beads", "routes.jsonl"), []byte("{\"prefix\":\"sl-\",\"path\":\"slumlords\"}\n"), 0o644); err != nil {
		t.Fatalf("write routes.jsonl: %v", err)
	}

	// Capture the args bd was invoked with.
	binDir := t.TempDir()
	logPath := filepath.Join(binDir, "bd.args")
	bdPath := filepath.Join(binDir, "bd")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" > " + logPath + "\nexit 0\n"
	if err := os.WriteFile(bdPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write bd stub: %v", err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	// Force the fallback path by returning an error from the store mutate.
	storeErr := errors.New("forced store failure")
	got := fallbackTrackingRelation(townRoot, "hq-cv-test", trackingDependsOnID(townRoot, "sl-abc"), true, storeErr)
	if got != nil {
		t.Fatalf("fallback returned error: %v", got)
	}

	args, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read bd.args: %v", err)
	}
	got2 := strings.TrimSpace(string(args))
	want := "dep add hq-cv-test external:sl:sl-abc --type=tracks"
	if got2 != want {
		t.Fatalf("bd args = %q, want %q", got2, want)
	}
}
