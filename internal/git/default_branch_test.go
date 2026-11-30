package git

import "testing"

func TestDetectDefaultBranchPrefersMainThenMaster(t *testing.T) {
	tests := []struct {
		name string
		refs []string
		want string
	}{
		{name: "main wins", refs: []string{"refs/remotes/origin/master", "refs/remotes/origin/main"}, want: "main"},
		{name: "master fallback", refs: []string{"refs/remotes/origin/master"}, want: "master"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := DetectDefaultBranch(test.refs, "", "")
			if got.Branch != test.want {
				t.Fatalf("Branch = %q, want %q", got.Branch, test.want)
			}
			if got.RequiresConfirmation {
				t.Fatalf("RequiresConfirmation = true, want false")
			}
		})
	}
}

func TestDetectDefaultBranchUsesRemoteHeadBeforeProviderDefault(t *testing.T) {
	got := DetectDefaultBranch(
		[]string{"refs/remotes/origin/trunk"},
		"refs/remotes/origin/trunk",
		"develop",
	)

	if got.Branch != "trunk" {
		t.Fatalf("Branch = %q, want trunk", got.Branch)
	}
	if !got.RequiresConfirmation {
		t.Fatal("custom default branch should require confirmation")
	}
}

func TestDetectDefaultBranchFallsBackToProviderDefault(t *testing.T) {
	got := DetectDefaultBranch(nil, "", "develop")

	if got.Branch != "develop" {
		t.Fatalf("Branch = %q, want develop", got.Branch)
	}
	if !got.RequiresConfirmation {
		t.Fatal("provider custom default should require confirmation")
	}
}

func TestDetectDefaultBranchFallsBackToOnlyAvailableRefWithConfirmation(t *testing.T) {
	got := DetectDefaultBranch([]string{"refs/heads/trunk"}, "", "")

	if got.Branch != "trunk" {
		t.Fatalf("Branch = %q, want trunk", got.Branch)
	}
	if !got.RequiresConfirmation {
		t.Fatal("custom local default should require confirmation")
	}
}
