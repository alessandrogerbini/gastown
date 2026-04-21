package daemon

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckpointDogInterval_Default(t *testing.T) {
	interval := checkpointDogInterval(nil)
	if interval != defaultCheckpointDogInterval {
		t.Errorf("expected default interval %v, got %v", defaultCheckpointDogInterval, interval)
	}
}

func TestCheckpointDogInterval_NilPatrols(t *testing.T) {
	config := &DaemonPatrolConfig{}
	interval := checkpointDogInterval(config)
	if interval != defaultCheckpointDogInterval {
		t.Errorf("expected default interval %v, got %v", defaultCheckpointDogInterval, interval)
	}
}

func TestCheckpointDogInterval_NilCheckpointDog(t *testing.T) {
	config := &DaemonPatrolConfig{
		Patrols: &PatrolsConfig{},
	}
	interval := checkpointDogInterval(config)
	if interval != defaultCheckpointDogInterval {
		t.Errorf("expected default interval %v, got %v", defaultCheckpointDogInterval, interval)
	}
}

func TestCheckpointDogInterval_Configured(t *testing.T) {
	config := &DaemonPatrolConfig{
		Patrols: &PatrolsConfig{
			CheckpointDog: &CheckpointDogConfig{
				Enabled:     true,
				IntervalStr: "5m",
			},
		},
	}
	interval := checkpointDogInterval(config)
	if interval != 5*time.Minute {
		t.Errorf("expected 5m, got %v", interval)
	}
}

func TestCheckpointDogInterval_InvalidFallsBack(t *testing.T) {
	config := &DaemonPatrolConfig{
		Patrols: &PatrolsConfig{
			CheckpointDog: &CheckpointDogConfig{
				Enabled:     true,
				IntervalStr: "not-a-duration",
			},
		},
	}
	interval := checkpointDogInterval(config)
	if interval != defaultCheckpointDogInterval {
		t.Errorf("expected default interval for invalid config, got %v", interval)
	}
}

func TestCheckpointDogInterval_ZeroFallsBack(t *testing.T) {
	config := &DaemonPatrolConfig{
		Patrols: &PatrolsConfig{
			CheckpointDog: &CheckpointDogConfig{
				Enabled:     true,
				IntervalStr: "0s",
			},
		},
	}
	interval := checkpointDogInterval(config)
	if interval != defaultCheckpointDogInterval {
		t.Errorf("expected default interval for zero config, got %v", interval)
	}
}

func TestCheckpointDeadMarker_WriteHasRemove(t *testing.T) {
	polecatDir := t.TempDir()
	markerPath := filepath.Join(polecatDir, checkpointDeadMarker)

	if hasCheckpointDeadMarker(polecatDir) {
		t.Fatalf("marker unexpectedly present in fresh dir")
	}

	if err := writeCheckpointDeadMarker(polecatDir); err != nil {
		t.Fatalf("writeCheckpointDeadMarker: %v", err)
	}
	if !hasCheckpointDeadMarker(polecatDir) {
		t.Fatalf("hasCheckpointDeadMarker returned false after write")
	}

	body, err := os.ReadFile(markerPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if _, err := time.Parse(time.RFC3339, string(body[:len(body)-1])); err != nil {
		t.Fatalf("marker body %q is not RFC3339: %v", string(body), err)
	}

	// Overwrite is permitted (idempotent).
	if err := writeCheckpointDeadMarker(polecatDir); err != nil {
		t.Fatalf("writeCheckpointDeadMarker second call: %v", err)
	}

	if err := removeCheckpointDeadMarker(polecatDir); err != nil {
		t.Fatalf("removeCheckpointDeadMarker: %v", err)
	}
	if hasCheckpointDeadMarker(polecatDir) {
		t.Fatalf("marker still present after remove")
	}

	// Remove on absent marker is a no-op.
	if err := removeCheckpointDeadMarker(polecatDir); err != nil {
		t.Fatalf("removeCheckpointDeadMarker on absent marker: %v", err)
	}
}

func TestCheckpointDogEnabled(t *testing.T) {
	// Nil config → disabled (opt-in patrol)
	if IsPatrolEnabled(nil, "checkpoint_dog") {
		t.Error("expected checkpoint_dog disabled for nil config")
	}

	// Explicitly enabled
	config := &DaemonPatrolConfig{
		Patrols: &PatrolsConfig{
			CheckpointDog: &CheckpointDogConfig{
				Enabled: true,
			},
		},
	}
	if !IsPatrolEnabled(config, "checkpoint_dog") {
		t.Error("expected checkpoint_dog enabled")
	}

	// Explicitly disabled
	config.Patrols.CheckpointDog.Enabled = false
	if IsPatrolEnabled(config, "checkpoint_dog") {
		t.Error("expected checkpoint_dog disabled when Enabled=false")
	}
}
