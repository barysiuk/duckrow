package tui

import (
	"testing"

	"github.com/barysiuk/duckrow/internal/core/system"
)

func TestSourceAssetInstallOptionsFiltersSelectedName(t *testing.T) {
	targets, err := system.ByNames([]string{"opencode", "claude-code"})
	if err != nil {
		t.Fatalf("resolving target systems: %v", err)
	}

	opts := sourceAssetInstallOptions("/tmp/project", targets, "ship", "abc123", true)

	if opts.TargetDir != "/tmp/project" {
		t.Fatalf("TargetDir = %q, want %q", opts.TargetDir, "/tmp/project")
	}
	if opts.NameFilter != "ship" {
		t.Fatalf("NameFilter = %q, want %q", opts.NameFilter, "ship")
	}
	if opts.Commit != "abc123" {
		t.Fatalf("Commit = %q, want %q", opts.Commit, "abc123")
	}
	if !opts.IncludeInternal {
		t.Fatal("IncludeInternal = false, want true")
	}
	if len(opts.TargetSystems) != len(targets) {
		t.Fatalf("TargetSystems len = %d, want %d", len(opts.TargetSystems), len(targets))
	}
	for i := range targets {
		if opts.TargetSystems[i].Name() != targets[i].Name() {
			t.Fatalf("TargetSystems[%d] = %q, want %q", i, opts.TargetSystems[i].Name(), targets[i].Name())
		}
	}
}
