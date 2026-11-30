package plan

import (
	"path/filepath"
	"testing"
	"time"
)

func TestBranchNameAppliesNamespacePrefix(t *testing.T) {
	tests := []struct {
		name   string
		prefix string
		slug   string
		want   string
	}{
		{name: "adds slash to prefix", prefix: "hef", slug: "fix-login", want: "hef/fix-login"},
		{name: "keeps slash suffix", prefix: "hef/", slug: "fix-login", want: "hef/fix-login"},
		{name: "does not double-prefix", prefix: "hef/", slug: "hef/fix-login", want: "hef/fix-login"},
		{name: "empty prefix keeps slug", prefix: "", slug: "fix-login", want: "fix-login"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := BranchName(test.prefix, test.slug)
			if got != test.want {
				t.Fatalf("BranchName(%q, %q) = %q, want %q", test.prefix, test.slug, got, test.want)
			}
		})
	}
}

func TestWorktreePathMirrorsBranchName(t *testing.T) {
	root := t.TempDir()
	got := WorktreePath(root, "hef/fix-login")
	want := filepath.Join(root, "hef", "fix-login")

	if got != want {
		t.Fatalf("WorktreePath() = %q, want %q", got, want)
	}
}

func TestExistingBranchVariantUsesTimestamp(t *testing.T) {
	now := time.Date(2026, 5, 29, 15, 4, 5, 0, time.UTC)
	got := ExistingBranchVariant("hef/fix-login", now)
	want := "hef/fix-login.20260529-150405"

	if got != want {
		t.Fatalf("ExistingBranchVariant() = %q, want %q", got, want)
	}
}
