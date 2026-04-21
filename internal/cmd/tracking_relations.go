package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	beadsdk "github.com/steveyegge/beads"
	"github.com/steveyegge/gastown/internal/beads"
)

var (
	addTrackingRelationFn    = addTrackingRelation
	removeTrackingRelationFn = removeTrackingRelation
)

func addTrackingRelation(townRoot, trackerID, issueID string) error {
	targetID := trackingDependsOnID(townRoot, issueID)
	if err := mutateTrackingRelationViaStore(townRoot, trackerID, targetID, true); err != nil {
		return fallbackTrackingRelation(townRoot, trackerID, targetID, true, err)
	}
	return nil
}

func removeTrackingRelation(townRoot, trackerID, issueID string) error {
	targetID := trackingDependsOnID(townRoot, issueID)
	if err := mutateTrackingRelationViaStore(townRoot, trackerID, targetID, false); err != nil {
		return fallbackTrackingRelation(townRoot, trackerID, targetID, false, err)
	}
	return nil
}

func mutateTrackingRelationViaStore(townRoot, trackerID, targetID string, add bool) error {
	resolvedBeads := beads.ResolveBeadsDir(townRoot)
	if resolvedBeads == "" {
		return fmt.Errorf("resolving town beads dir")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	b := beads.NewWithBeadsDir(townRoot, resolvedBeads)
	store, cleanup, err := b.OpenStore(ctx)
	if err != nil {
		return err
	}
	defer cleanup()

	actor := os.Getenv("BD_ACTOR")
	if actor == "" {
		actor = detectSender()
	}

	if add {
		dep := &beadsdk.Dependency{
			IssueID:     trackerID,
			DependsOnID: targetID,
			Type:        beadsdk.DependencyType("tracks"),
		}
		return store.AddDependency(ctx, dep, actor)
	}

	return store.RemoveDependency(ctx, trackerID, targetID, actor)
}

// fallbackTrackingRelation invokes `bd dep add/remove` against the town beads
// dir. targetID must already be in the store-ready form: cross-rig refs must
// be wrapped as `external:<rig>:<id>` so bd skips the local lookup that would
// otherwise fail (gt-8ea).
func fallbackTrackingRelation(townRoot, trackerID, targetID string, add bool, storeErr error) error {
	args := []string{"dep", "add", trackerID, targetID, "--type=tracks"}
	if !add {
		args = []string{"dep", "remove", trackerID, targetID, "--type=tracks"}
	}

	if out, err := BdCmd(args...).Dir(townRoot).WithAutoCommit().StripBeadsDir().CombinedOutput(); err != nil {
		output := strings.TrimSpace(string(out))
		if output == "" {
			return fmt.Errorf("tracking relation via store failed: %w; fallback bd path failed: %w", storeErr, err)
		}
		return fmt.Errorf("tracking relation via store failed: %w; fallback bd path failed: %w; output: %s", storeErr, err, output)
	}

	return nil
}

func trackingDependsOnID(townRoot, issueID string) string {
	if strings.HasPrefix(issueID, "external:") {
		return issueID
	}

	prefix := beads.ExtractPrefix(issueID)
	if prefix == "" {
		return issueID
	}

	if rigName := beads.GetRigNameForPrefix(townRoot, prefix); rigName != "" {
		return fmt.Sprintf("external:%s:%s", strings.TrimSuffix(prefix, "-"), issueID)
	}

	return issueID
}
