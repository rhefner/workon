package plan

import (
	"path/filepath"
	"testing"
)

func TestMainLayoutCurrentKeepsCheckoutAsMain(t *testing.T) {
	current := filepath.Join(t.TempDir(), "repo")

	decision := PlanMainLayout(current, MainLayoutCurrent)

	if decision.MainPath != current {
		t.Fatalf("MainPath = %q, want current checkout %q", decision.MainPath, current)
	}
	if decision.RequiresMove {
		t.Fatal("current layout should not require a move")
	}
}

func TestMainLayoutDedicatedMovesMainToSiblingMain(t *testing.T) {
	root := t.TempDir()
	current := filepath.Join(root, "repo")

	decision := PlanMainLayout(current, MainLayoutDedicated)

	want := filepath.Join(root, "main")
	if decision.MainPath != want {
		t.Fatalf("MainPath = %q, want %q", decision.MainPath, want)
	}
	if !decision.RequiresMove {
		t.Fatal("dedicated layout should require moving the main checkout")
	}
}
