package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/rhefner/workon/internal/protocol"
)

type noUpstreamBranch struct {
	Name          string `json:"name"`
	Upstream      string `json:"upstream,omitempty"`
	UpstreamState string `json:"upstreamState"`
	WorktreePath  string `json:"worktreePath,omitempty"`
	Dirty         bool   `json:"dirty"`
	MissingOrigin int    `json:"missingOrigin"`
	PR            prInfo `json:"pr"`
}

type prInfo struct {
	Number int    `json:"number,omitempty"`
	State  string `json:"state"`
	URL    string `json:"url,omitempty"`
	Title  string `json:"title,omitempty"`
}

type ghPR struct {
	Number      int    `json:"number"`
	State       string `json:"state"`
	MergedAt    string `json:"mergedAt"`
	ClosedAt    string `json:"closedAt"`
	URL         string `json:"url"`
	Title       string `json:"title"`
	HeadRefName string `json:"headRefName"`
}

type branchRefInfo struct {
	Name          string
	Upstream      string
	UpstreamState string
}

func runBranchesNoUpstream(stdout io.Writer, stderr io.Writer, remove bool, force bool, jsonMode bool) (protocol.Response, error) {
	branches, err := branchesNoUpstream(stderr)
	if err != nil {
		return protocol.Response{}, err
	}
	if remove {
		results, err := removeNoUpstreamBranches(branches, force)
		if err != nil {
			return protocol.Response{}, err
		}
		if jsonMode {
			return protocol.Response{Version: protocol.Version, Action: protocol.ActionNone, Message: "removed no-upstream branches", Data: results}, nil
		}
		printBranchRemoval(stdout, results)
		return protocol.Response{Version: protocol.Version, Action: protocol.ActionNone, Message: "removed no-upstream branches"}, nil
	}
	if jsonMode {
		return protocol.Response{Version: protocol.Version, Action: protocol.ActionNone, Message: "branches with no upstream", Data: branches}, nil
	}
	printNoUpstreamBranches(stdout, branches)
	return protocol.Response{Version: protocol.Version, Action: protocol.ActionNone, Message: "branches with no upstream"}, nil
}

func branchesNoUpstream(stderr io.Writer) ([]noUpstreamBranch, error) {
	if err := gitRun("fetch", "--prune", "origin"); err != nil {
		fmt.Fprintf(stderr, "warning: git fetch --prune origin failed; using local refs: %v\n", err)
	}
	worktrees, err := listWorktrees()
	if err != nil {
		return nil, err
	}
	worktreeByBranch := map[string]string{}
	for _, worktree := range worktrees {
		if worktree.Branch != "" {
			worktreeByBranch[worktree.Branch] = worktree.Path
		}
	}
	refs, err := listLocalBranchRefs()
	if err != nil {
		return nil, err
	}
	var candidates []noUpstreamBranch
	for _, ref := range refs {
		if ref.UpstreamState == "present" {
			continue
		}
		worktreePath := worktreeByBranch[ref.Name]
		candidates = append(candidates, noUpstreamBranch{
			Name:          ref.Name,
			Upstream:      ref.Upstream,
			UpstreamState: ref.UpstreamState,
			WorktreePath:  worktreePath,
			Dirty:         worktreePath != "" && worktreeDirty(worktreePath),
		})
	}
	if err := populateMissingOrigin(candidates); err != nil {
		return nil, err
	}
	prsByBranch, err := githubPRsForBranches(candidateBranchNames(candidates))
	if err != nil {
		return nil, err
	}
	branches := make([]noUpstreamBranch, 0, len(candidates))
	for _, branch := range candidates {
		pr, ok := prsByBranch[branch.Name]
		if !ok {
			pr = prInfo{State: "none"}
		}
		branch.PR = pr
		branches = append(branches, branch)
	}
	sort.Slice(branches, func(i, j int) bool { return branches[i].Name < branches[j].Name })
	return branches, nil
}

func listLocalBranchRefs() ([]branchRefInfo, error) {
	output, err := gitOutput("for-each-ref", "--format=%(refname:short)%00%(upstream:short)%00%(upstream:track)", "refs/heads")
	if err != nil {
		return nil, fmt.Errorf("list local branches: %w", err)
	}
	var refs []branchRefInfo
	for _, line := range strings.Split(strings.TrimRight(output, "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\x00")
		if len(parts) != 3 {
			return nil, fmt.Errorf("parse local branch ref %q", line)
		}
		upstreamState := "none"
		if parts[1] != "" {
			upstreamState = "present"
			if parts[2] == "[gone]" {
				upstreamState = "gone"
			}
		}
		refs = append(refs, branchRefInfo{Name: parts[0], Upstream: parts[1], UpstreamState: upstreamState})
	}
	return refs, nil
}

func populateMissingOrigin(branches []noUpstreamBranch) error {
	const workers = 8
	sem := make(chan struct{}, workers)
	errCh := make(chan error, 1)
	var wg sync.WaitGroup
	for i := range branches {
		i := i
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			count, err := commitsMissingFromOrigin(branches[i].Name)
			if err != nil {
				select {
				case errCh <- err:
				default:
				}
				return
			}
			branches[i].MissingOrigin = count
		}()
	}
	wg.Wait()
	select {
	case err := <-errCh:
		return err
	default:
		return nil
	}
}

func candidateBranchNames(branches []noUpstreamBranch) []string {
	names := make([]string, 0, len(branches))
	for _, branch := range branches {
		names = append(names, branch.Name)
	}
	return names
}

func branchUpstreamState(branch string) (string, string) {
	upstream, err := gitOutput("rev-parse", "--abbrev-ref", "--symbolic-full-name", branch+"@{upstream}")
	if err == nil {
		return strings.TrimSpace(upstream), "present"
	}
	remote := strings.TrimSpace(gitOutputOrEmpty("config", "--get", "branch."+branch+".remote"))
	merge := strings.TrimSpace(gitOutputOrEmpty("config", "--get", "branch."+branch+".merge"))
	if remote != "" && merge != "" {
		return remote + "/" + strings.TrimPrefix(merge, "refs/heads/"), "gone"
	}
	return "", "none"
}

func commitsMissingFromOrigin(branch string) (int, error) {
	output, err := gitOutput("rev-list", "--count", branch, "--not", "--remotes=origin")
	if err != nil {
		return 0, fmt.Errorf("count commits missing from origin for %s: %w", branch, err)
	}
	count, err := strconv.Atoi(strings.TrimSpace(output))
	if err != nil {
		return 0, fmt.Errorf("parse missing origin count for %s: %w", branch, err)
	}
	return count, nil
}

func githubPRForBranch(branch string) (prInfo, error) {
	command := exec.Command("gh", "pr", "list", "--state", "all", "--head", branch, "--json", "number,state,mergedAt,closedAt,url,title,headRefName")
	output, err := command.Output()
	if err != nil {
		return prInfo{}, fmt.Errorf("gh is required for pull request metadata: %w", err)
	}
	var prs []ghPR
	if err := json.Unmarshal(output, &prs); err != nil {
		return prInfo{}, fmt.Errorf("parse gh pr list for %s: %w", branch, err)
	}
	if len(prs) == 0 {
		return prInfo{State: "none"}, nil
	}
	return prInfoFromGHPR(prs[0]), nil
}

func githubPRsForBranches(branches []string) (map[string]prInfo, error) {
	prsByBranch := make(map[string]prInfo, len(branches))
	if len(branches) == 0 {
		return prsByBranch, nil
	}
	branchSet := make(map[string]struct{}, len(branches))
	for _, branch := range branches {
		branchSet[branch] = struct{}{}
	}
	command := exec.Command("gh", "pr", "list", "--state", "all", "--author", "@me", "--limit", "1000", "--json", "number,state,mergedAt,closedAt,url,title,headRefName")
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("gh required pull request metadata: %w", err)
	}
	var prs []ghPR
	if err := json.Unmarshal(output, &prs); err != nil {
		return nil, fmt.Errorf("parse gh pr list: %w", err)
	}
	for _, pr := range prs {
		if _, ok := branchSet[pr.HeadRefName]; !ok {
			continue
		}
		if _, exists := prsByBranch[pr.HeadRefName]; exists {
			continue
		}
		prsByBranch[pr.HeadRefName] = prInfoFromGHPR(pr)
	}
	return prsByBranch, nil
}

func prInfoFromGHPR(pr ghPR) prInfo {
	state := strings.ToLower(pr.State)
	if pr.MergedAt != "" {
		state = "merged"
	} else if state == "" {
		state = "unknown"
	}
	return prInfo{Number: pr.Number, State: state, URL: pr.URL, Title: pr.Title}
}

type branchRemovalResult struct {
	Branch string `json:"branch"`
	Action string `json:"action"`
	Reason string `json:"reason,omitempty"`
}

func removeNoUpstreamBranches(branches []noUpstreamBranch, force bool) ([]branchRemovalResult, error) {
	current := strings.TrimSpace(gitOutputOrEmpty("branch", "--show-current"))
	results := make([]branchRemovalResult, 0, len(branches))
	for _, branch := range branches {
		switch {
		case branch.Name == current:
			results = append(results, branchRemovalResult{Branch: branch.Name, Action: "skipped", Reason: "current branch"})
		case branch.MissingOrigin > 0:
			results = append(results, branchRemovalResult{Branch: branch.Name, Action: "skipped", Reason: "commits missing from origin"})
		case branch.Dirty && !force:
			results = append(results, branchRemovalResult{Branch: branch.Name, Action: "skipped", Reason: "dirty worktree"})
		default:
			if branch.WorktreePath != "" && branch.Dirty && force {
				if err := gitRun("worktree", "remove", "--force", branch.WorktreePath); err != nil {
					return nil, fmt.Errorf("remove dirty worktree for %s: %w", branch.Name, err)
				}
			}
			if err := gitRun("branch", "-D", branch.Name); err != nil {
				return nil, fmt.Errorf("delete branch %s: %w", branch.Name, err)
			}
			results = append(results, branchRemovalResult{Branch: branch.Name, Action: "removed"})
		}
	}
	return results, nil
}

func printNoUpstreamBranches(output io.Writer, branches []noUpstreamBranch) {
	for _, branch := range branches {
		fmt.Fprintln(output, formatNoUpstreamBranch(branch))
	}
}

func formatNoUpstreamBranch(branch noUpstreamBranch) string {
	worktree := "-"
	if branch.WorktreePath != "" {
		worktree = branch.WorktreePath
	}
	upstream := branch.UpstreamState
	if branch.Upstream != "" {
		upstream += ":" + branch.Upstream
	}
	return fmt.Sprintf("%s upstream=%s dirty=%s worktree=%s missing_origin=%d pr=%s", branch.Name, upstream, yesNo(branch.Dirty), worktree, branch.MissingOrigin, formatPR(branch.PR))
}

func printBranchRemoval(output io.Writer, results []branchRemovalResult) {
	for _, result := range results {
		if result.Reason == "" {
			fmt.Fprintf(output, "%s %s\n", result.Action, result.Branch)
		} else {
			fmt.Fprintf(output, "%s %s reason=%s\n", result.Action, result.Branch, result.Reason)
		}
	}
}

func formatPR(pr prInfo) string {
	if pr.State == "none" || pr.Number == 0 {
		return pr.State
	}
	return fmt.Sprintf("%s #%d", pr.State, pr.Number)
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}
