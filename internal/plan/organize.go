package plan

import (
	"path/filepath"
	"strings"
)

type OrganizeAction string

const (
	OrganizeMove  OrganizeAction = "move"
	OrganizeSkip  OrganizeAction = "skip"
	OrganizeBlock OrganizeAction = "block"
)

type WorktreeStatus struct {
	Path           string
	Branch         string
	Dirty          bool
	Locked         bool
	Detached       bool
	Prunable       bool
	PrunableReason string
}

type OrganizeOptions struct {
	Force         bool
	ExistingPaths map[string]bool
}

type OrganizePlan struct {
	Items []OrganizeItem `json:"items"`
}

type OrganizeItem struct {
	Source               string         `json:"source"`
	Destination          string         `json:"destination"`
	Branch               string         `json:"branch"`
	Action               OrganizeAction `json:"action"`
	Reason               string         `json:"reason,omitempty"`
	Detail               string         `json:"detail,omitempty"`
	RequiresConfirmation bool           `json:"requiresConfirmation"`
}

func PlanOrganize(root string, entries []WorktreeStatus, options OrganizeOptions) OrganizePlan {
	plan := OrganizePlan{Items: make([]OrganizeItem, 0, len(entries))}
	for _, entry := range entries {
		item := OrganizeItem{
			Source:      entry.Path,
			Destination: WorktreePath(root, entry.Branch),
			Branch:      entry.Branch,
			Action:      OrganizeMove,
		}

		switch {
		case IsAgentWorktree(entry.Path, entry.Branch):
			item.Action = OrganizeSkip
			item.Reason = "agent worktree"
		case entry.Prunable:
			item.Action = OrganizeBlock
			item.Reason = "run git worktree repair"
			item.Detail = entry.PrunableReason
		case entry.Locked:
			item.Action = OrganizeBlock
			item.Reason = "locked worktree"
		case entry.Detached:
			item.Action = OrganizeBlock
			item.Reason = "detached worktree"
		case entry.Dirty && !options.Force:
			item.Action = OrganizeBlock
			item.Reason = "dirty worktree"
		case options.ExistingPaths[item.Destination]:
			item.Action = OrganizeBlock
			item.Reason = "destination exists"
		case samePath(entry.Path, item.Destination):
			item.Action = OrganizeSkip
			item.Reason = "already organized"
		case entry.Dirty && options.Force:
			item.RequiresConfirmation = true
		}

		plan.Items = append(plan.Items, item)
	}
	return plan
}

func IsAgentWorktree(path string, branch string) bool {
	cleanPath := filepath.ToSlash(filepath.Clean(path))
	if strings.Contains(cleanPath, "/.codex/worktrees/") ||
		strings.Contains(cleanPath, "/.agents/worktrees/") ||
		strings.Contains(cleanPath, "/.claude/worktrees/") {
		return true
	}

	for _, prefix := range []string{"codex/", "claude/", "agent/", "agents/"} {
		if strings.HasPrefix(branch, prefix) {
			return true
		}
	}
	return false
}

func samePath(left string, right string) bool {
	return filepath.Clean(left) == filepath.Clean(right)
}
