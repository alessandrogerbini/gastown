package cmd

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/steveyegge/gastown/internal/beads"
)

func TestOutputMoleculeStatus_StandaloneFormulaShowsVars(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	tempDir := t.TempDir()
	if err := os.Chdir(tempDir); err != nil {
		t.Fatalf("chdir tempDir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	status := MoleculeStatusInfo{
		HasWork:         true,
		PinnedBead:      &beads.Issue{ID: "gt-wisp-xyz", Title: "Standalone formula work"},
		AttachedFormula: "mol-release",
		AttachedVars:    []string{"version=1.2.3", "channel=stable"},
	}

	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	outputMoleculeStatus(status)

	w.Close()
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	os.Stdout = oldStdout
	output := buf.String()

	if !strings.Contains(output, "📐 Formula: mol-release") {
		t.Fatalf("expected formula in output, got:\n%s", output)
	}
	if !strings.Contains(output, "--var version=1.2.3") || !strings.Contains(output, "--var channel=stable") {
		t.Fatalf("expected formula vars in output, got:\n%s", output)
	}
}

func TestOutputMoleculeStatus_FormulaWispShowsWorkflowContext(t *testing.T) {
	status := MoleculeStatusInfo{
		HasWork:         true,
		PinnedBead:      &beads.Issue{ID: "tool-wisp-demo", Title: "demo-hello"},
		AttachedFormula: "demo-hello",
		Progress: &MoleculeProgressInfo{
			RootID:     "tool-wisp-demo",
			RootTitle:  "demo-hello",
			TotalSteps: 3,
			DoneSteps:  0,
			ReadySteps: []string{"tool-wisp-step-1"},
		},
		NextAction: "Show the workflow steps: gt prime or bd mol current tool-wisp-demo",
	}

	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	outputMoleculeStatus(status)

	w.Close()
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	os.Stdout = oldStdout
	output := buf.String()

	if !strings.Contains(output, "📐 Formula: demo-hello") {
		t.Fatalf("expected formula line in output, got:\n%s", output)
	}
	if strings.Contains(output, "No molecule attached") {
		t.Fatalf("formula wisp should not be rendered as naked work, got:\n%s", output)
	}
	if strings.Contains(output, "Attach a molecule to start work") {
		t.Fatalf("formula wisp should not suggest gt mol attach, got:\n%s", output)
	}
	if !strings.Contains(output, "Show the workflow steps: gt prime or bd mol current tool-wisp-demo") {
		t.Fatalf("expected workflow next action, got:\n%s", output)
	}
}

// TestSortIssuesByNewestFirst verifies hook lookups surface the most recent
// bead when multiple beads share status=hooked for one agent. Regression
// test for gt-cbz: after estop+thaw, stale handoff mail beads that remained
// status=hooked could be returned ahead of the current session's handoff,
// because lookup call sites took hookedBeads[0] without sorting.
func TestSortIssuesByNewestFirst(t *testing.T) {
	issues := []*beads.Issue{
		{ID: "hq-old", Title: "old handoff", CreatedAt: "2026-04-10T12:00:00Z"},
		{ID: "hq-newest", Title: "current handoff", CreatedAt: "2026-04-21T18:00:00Z"},
		{ID: "hq-mid", Title: "middle handoff", CreatedAt: "2026-04-15T09:00:00Z"},
	}

	sortIssuesByNewestFirst(issues)

	if issues[0].ID != "hq-newest" {
		t.Errorf("expected newest bead (hq-newest) first, got %s", issues[0].ID)
	}
	if issues[1].ID != "hq-mid" {
		t.Errorf("expected mid bead (hq-mid) second, got %s", issues[1].ID)
	}
	if issues[2].ID != "hq-old" {
		t.Errorf("expected oldest bead (hq-old) last, got %s", issues[2].ID)
	}
}

// TestSortIssuesByNewestFirst_MissingCreatedAt verifies the sort is stable
// and does not panic when CreatedAt is empty on some issues.
func TestSortIssuesByNewestFirst_MissingCreatedAt(t *testing.T) {
	issues := []*beads.Issue{
		{ID: "hq-a"},
		{ID: "hq-b", CreatedAt: "2026-04-21T18:00:00Z"},
		{ID: "hq-c"},
	}

	sortIssuesByNewestFirst(issues)

	// The one with a timestamp should sort first; others preserve order.
	if issues[0].ID != "hq-b" {
		t.Errorf("expected timestamped bead first, got %s", issues[0].ID)
	}
}
