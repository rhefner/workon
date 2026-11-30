package plan

import (
	"path/filepath"
	"testing"
)

func TestOrganizePlanExcludesAgentWorktrees(t *testing.T) {
	root := t.TempDir()
	entries := []WorktreeStatus{
		{Path: filepath.Join(root, ".codex", "worktrees", "abc", "repo"), Branch: "hef/work"},
		{Path: filepath.Join(root, "main", ".agents", "worktrees", "repo"), Branch: "hef/work"},
		{Path: filepath.Join(root, "agent"), Branch: "codex/try-thing"},
	}

	plan := PlanOrganize(root, entries, OrganizeOptions{})

	if len(plan.Items) != len(entries) {
		t.Fatalf("len(items) = %d, want %d", len(plan.Items), len(entries))
	}
	for _, item := range plan.Items {
		if item.Action != OrganizeSkip {
			t.Fatalf("agent worktree should be skipped: %#v", item)
		}
		if item.Reason != "agent worktree" {
			t.Fatalf("Reason = %q, want agent worktree", item.Reason)
		}
	}
}

func TestOrganizePlanBlocksDirtyWorktreesByDefault(t *testing.T) {
	root := t.TempDir()
	entry := WorktreeStatus{
		Path:   filepath.Join(root, "old-feature"),
		Branch: "hef/feature",
		Dirty:  true,
	}

	plan := PlanOrganize(root, []WorktreeStatus{entry}, OrganizeOptions{})

	if plan.Items[0].Action != OrganizeBlock {
		t.Fatalf("Action = %q, want block: %#v", plan.Items[0].Action, plan.Items[0])
	}
	if plan.Items[0].Reason != "dirty worktree" {
		t.Fatalf("Reason = %q, want dirty worktree", plan.Items[0].Reason)
	}
}

func TestOrganizePlanAllowsDirtyWorktreesWithForce(t *testing.T) {
	root := t.TempDir()
	entry := WorktreeStatus{
		Path:   filepath.Join(root, "old-feature"),
		Branch: "hef/feature",
		Dirty:  true,
	}

	plan := PlanOrganize(root, []WorktreeStatus{entry}, OrganizeOptions{Force: true})
	item := plan.Items[0]

	if item.Action != OrganizeMove {
		t.Fatalf("Action = %q, want move: %#v", item.Action, item)
	}
	if !item.RequiresConfirmation {
		t.Fatal("forced dirty move should require explicit confirmation")
	}
}

func TestOrganizePlanMirrorsBranchNameAndRefusesCollisions(t *testing.T) {
	root := t.TempDir()
	destination := filepath.Join(root, "hef", "feature")
	entries := []WorktreeStatus{
		{Path: filepath.Join(root, "old-feature"), Branch: "hef/feature"},
	}

	plan := PlanOrganize(root, entries, OrganizeOptions{ExistingPaths: map[string]bool{destination: true}})
	item := plan.Items[0]

	if item.Destination != destination {
		t.Fatalf("Destination = %q, want %q", item.Destination, destination)
	}
	if item.Action != OrganizeBlock {
		t.Fatalf("Action = %q, want block: %#v", item.Action, item)
	}
	if item.Reason != "destination exists" {
		t.Fatalf("Reason = %q, want destination exists", item.Reason)
	}
}

func TestOrganizePlanRecommendsRepairForPrunableWorktrees(t *testing.T) {
	root := t.TempDir()
	entry := WorktreeStatus{
		Path:           filepath.Join(root, "missing"),
		Branch:         "hef/missing",
		Prunable:       true,
		PrunableReason: "gitdir file points to non-existent location",
	}

	plan := PlanOrganize(root, []WorktreeStatus{entry}, OrganizeOptions{})
	item := plan.Items[0]

	if item.Action != OrganizeBlock {
		t.Fatalf("Action = %q, want block: %#v", item.Action, item)
	}
	if item.Reason != "run git worktree repair" {
		t.Fatalf("Reason = %q, want repair guidance", item.Reason)
	}
	if item.Detail != "gitdir file points to non-existent location" {
		t.Fatalf("Detail = %q, want prunable reason", item.Detail)
	}
}
