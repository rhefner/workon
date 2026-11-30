package git

import "testing"

func TestParseWorktreeListPorcelain(t *testing.T) {
	input := `worktree /repo
HEAD 1111111111111111111111111111111111111111
branch refs/heads/main

worktree /repo/hef/fix-login
HEAD 2222222222222222222222222222222222222222
branch refs/heads/hef/fix-login

worktree /repo/tmp-agent
HEAD 3333333333333333333333333333333333333333
detached
locked agent owns this

worktree /repo/missing
HEAD 4444444444444444444444444444444444444444
branch refs/heads/hef/missing
prunable gitdir file points to non-existent location

`

	worktrees, err := ParseWorktreeListPorcelain(input)
	if err != nil {
		t.Fatalf("ParseWorktreeListPorcelain returned error: %v", err)
	}
	if len(worktrees) != 4 {
		t.Fatalf("len(worktrees) = %d, want 4", len(worktrees))
	}

	if worktrees[0].Path != "/repo" || worktrees[0].Branch != "main" || worktrees[0].HEAD != "1111111111111111111111111111111111111111" {
		t.Fatalf("unexpected main worktree: %#v", worktrees[0])
	}
	if worktrees[1].Path != "/repo/hef/fix-login" || worktrees[1].Branch != "hef/fix-login" {
		t.Fatalf("unexpected branch worktree: %#v", worktrees[1])
	}
	if !worktrees[2].Detached || !worktrees[2].Locked || worktrees[2].LockReason != "agent owns this" {
		t.Fatalf("unexpected locked detached worktree: %#v", worktrees[2])
	}
	if !worktrees[3].Prunable || worktrees[3].PrunableReason != "gitdir file points to non-existent location" {
		t.Fatalf("unexpected prunable worktree: %#v", worktrees[3])
	}
}

func TestParseWorktreeListPorcelainRejectsMalformedWorktreeLine(t *testing.T) {
	_, err := ParseWorktreeListPorcelain("worktree\n")
	if err == nil {
		t.Fatal("expected malformed worktree line error")
	}
}
