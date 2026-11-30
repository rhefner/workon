package git

import (
	"fmt"
	"strings"
)

type Worktree struct {
	Path           string
	HEAD           string
	Branch         string
	Detached       bool
	Locked         bool
	LockReason     string
	Prunable       bool
	PrunableReason string
}

func ParseWorktreeListPorcelain(output string) ([]Worktree, error) {
	var worktrees []Worktree
	var current *Worktree

	flush := func() {
		if current != nil {
			worktrees = append(worktrees, *current)
			current = nil
		}
	}

	for lineNumber, line := range strings.Split(output, "\n") {
		if line == "" {
			flush()
			continue
		}

		key, value, hasValue := strings.Cut(line, " ")
		switch key {
		case "worktree":
			flush()
			if !hasValue || value == "" {
				return nil, fmt.Errorf("line %d: malformed worktree line", lineNumber+1)
			}
			current = &Worktree{Path: value}
		case "HEAD":
			if current == nil || !hasValue || value == "" {
				return nil, fmt.Errorf("line %d: malformed HEAD line", lineNumber+1)
			}
			current.HEAD = value
		case "branch":
			if current == nil || !hasValue || value == "" {
				return nil, fmt.Errorf("line %d: malformed branch line", lineNumber+1)
			}
			current.Branch = strings.TrimPrefix(value, "refs/heads/")
		case "detached":
			if current == nil {
				return nil, fmt.Errorf("line %d: detached without worktree", lineNumber+1)
			}
			current.Detached = true
		case "locked":
			if current == nil {
				return nil, fmt.Errorf("line %d: locked without worktree", lineNumber+1)
			}
			current.Locked = true
			if hasValue {
				current.LockReason = value
			}
		case "prunable":
			if current == nil {
				return nil, fmt.Errorf("line %d: prunable without worktree", lineNumber+1)
			}
			current.Prunable = true
			if hasValue {
				current.PrunableReason = value
			}
		}
	}
	flush()

	return worktrees, nil
}
