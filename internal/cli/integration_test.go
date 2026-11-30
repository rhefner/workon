package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	workonconfig "github.com/rhefner/workon/internal/config"
	workongit "github.com/rhefner/workon/internal/git"
	"github.com/rhefner/workon/internal/protocol"
)

func TestInferManagedWorktreeRootFromMirroredBranchPaths(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "infra-repo")
	current := filepath.Join(root, "hef", "PROJ-101")
	worktrees := []workongit.Worktree{
		{Path: filepath.Join(root, "main"), Branch: "main"},
		{Path: filepath.Join(root, "env", "staging"), Branch: "env/staging"},
		{Path: filepath.Join(root, "hef", "PROJ-101"), Branch: "hef/PROJ-101"},
		{Path: filepath.Join(root, "hef-dev"), Branch: "hef/dev"},
		{Path: filepath.Join(tmp, "codex", "infra-repo"), Detached: true},
	}

	got := inferManagedWorktreeRoot(current, worktrees)
	if got != root {
		t.Fatalf("inferManagedWorktreeRoot() = %q, want %q", got, root)
	}
}

func TestInferManagedWorktreeRootFallsBackForNonMirroredLayout(t *testing.T) {
	current := filepath.Join(t.TempDir(), "repo")
	worktrees := []workongit.Worktree{{Path: current, Branch: "main"}}

	got := inferManagedWorktreeRoot(current, worktrees)
	want := filepath.Dir(current)
	if got != want {
		t.Fatalf("inferManagedWorktreeRoot() = %q, want %q", got, want)
	}
}

func TestRunJSONCreatesBranchWorktreeAndRequestsCD(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("USER", "hef")
	t.Chdir(repo)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json", "--branch", "feature", "--base", "main"}, &stdout, &stderr)
	if exitCode != protocol.ExitCD {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitCD, stderr.String(), stdout.String())
	}

	var response protocol.Response
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
		t.Fatalf("unmarshal response: %v\n%s", err, stdout.String())
	}

	realTmp, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		t.Fatalf("resolve temp dir: %v", err)
	}
	wantPath := filepath.Join(realTmp, "hef", "feature")
	if response.Action != protocol.ActionCD || response.CWD != wantPath {
		t.Fatalf("response = %#v, want cd to %q", response, wantPath)
	}
	if _, err := os.Stat(filepath.Join(wantPath, "README.md")); err != nil {
		t.Fatalf("worktree was not created at %s: %v", wantPath, err)
	}
}

func TestRunJSONCreatesBranchWorktreeFromPositionalSlug(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("USER", "hef")
	t.Chdir(repo)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json", "feature"}, &stdout, &stderr)
	if exitCode != protocol.ExitCD {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitCD, stderr.String(), stdout.String())
	}

	var response protocol.Response
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
		t.Fatalf("unmarshal response: %v\n%s", err, stdout.String())
	}
	if response.Action != protocol.ActionCD {
		t.Fatalf("Action = %q, want cd", response.Action)
	}
	if branch := strings.TrimSpace(gitOutputForTest(t, response.CWD, "branch", "--show-current")); branch != "hef/feature" {
		t.Fatalf("worktree branch = %q, want hef/feature", branch)
	}
}

func TestRunJSONCreatesSiblingInsideExistingBranchPrefixDirectory(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "infra-repo")
	main := filepath.Join(root, "main")
	runGit(t, tmp, "init", "--initial-branch=main", main)
	runGit(t, main, "config", "user.email", "workon@example.test")
	runGit(t, main, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(main, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, main, "add", "README.md")
	runGit(t, main, "commit", "-m", "initial")

	prefixDir := filepath.Join(root, "hef")
	if err := os.MkdirAll(prefixDir, 0o755); err != nil {
		t.Fatalf("mkdir prefix dir: %v", err)
	}
	current := filepath.Join(prefixDir, "PROJ-101")
	runGit(t, main, "worktree", "add", "-b", "hef/PROJ-101", current)

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("USER", "hef")
	t.Chdir(current)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json", "--branch", "PROJ-102-deploy-retry-modal"}, &stdout, &stderr)
	if exitCode != protocol.ExitCD {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitCD, stderr.String(), stdout.String())
	}

	var response protocol.Response
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
		t.Fatalf("unmarshal response: %v\n%s", err, stdout.String())
	}
	realTmp, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		t.Fatalf("resolve temp dir: %v", err)
	}
	wantPath := filepath.Join(realTmp, "infra-repo", "hef", "PROJ-102-deploy-retry-modal")
	if response.CWD != wantPath {
		t.Fatalf("CWD = %q, want %q", response.CWD, wantPath)
	}
	if branch := strings.TrimSpace(gitOutputForTest(t, response.CWD, "branch", "--show-current")); branch != "hef/PROJ-102-deploy-retry-modal" {
		t.Fatalf("worktree branch = %q, want hef/PROJ-102-deploy-retry-modal", branch)
	}
}

func TestRunJSONCreatesBranchFromDetectedDefaultWhenBaseOmitted(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("main\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")
	runGit(t, repo, "switch", "-c", "scratch")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("scratch\n"), 0o644); err != nil {
		t.Fatalf("write scratch README: %v", err)
	}
	runGit(t, repo, "commit", "-am", "scratch")

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("USER", "hef")
	t.Chdir(repo)
	writeWorkonConfig(t, `{"defaultBase":"main"}`)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json", "--branch", "feature"}, &stdout, &stderr)
	if exitCode != protocol.ExitCD {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitCD, stderr.String(), stdout.String())
	}

	var response protocol.Response
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	readme, err := os.ReadFile(filepath.Join(response.CWD, "README.md"))
	if err != nil {
		t.Fatalf("read worktree README: %v", err)
	}
	if string(readme) != "main\n" {
		t.Fatalf("worktree should be based on detected main branch, got README %q", string(readme))
	}
}

func TestRunJSONRequiresConfirmationForCustomDetectedDefault(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", "--initial-branch", "trunk", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("trunk\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("USER", "hef")
	t.Chdir(repo)
	writeWorkonConfig(t, `{"defaultBase":"main"}`)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json", "--branch", "feature"}, &stdout, &stderr)
	if exitCode != protocol.ExitError {
		t.Fatalf("exit = %d, want %d", exitCode, protocol.ExitError)
	}
	if !strings.Contains(stderr.String(), "confirm default branch") {
		t.Fatalf("stderr should ask for default branch confirmation, got %q", stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	exitCode = Run([]string{"--json", "--branch", "feature", "--confirm"}, &stdout, &stderr)
	if exitCode != protocol.ExitCD {
		t.Fatalf("confirmed exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitCD, stderr.String(), stdout.String())
	}
}

func TestRunJSONCreatesBranchFromCurrentByDefault(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("main\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")
	runGit(t, repo, "switch", "-c", "scratch")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("scratch\n"), 0o644); err != nil {
		t.Fatalf("write scratch README: %v", err)
	}
	runGit(t, repo, "commit", "-am", "scratch")

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("USER", "hef")
	t.Chdir(repo)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json", "--branch", "feature"}, &stdout, &stderr)
	if exitCode != protocol.ExitCD {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitCD, stderr.String(), stdout.String())
	}

	var response protocol.Response
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
		t.Fatalf("unmarshal response: %v\n%s", err, stdout.String())
	}
	readme, err := os.ReadFile(filepath.Join(response.CWD, "README.md"))
	if err != nil {
		t.Fatalf("read worktree README: %v", err)
	}
	if string(readme) != "scratch\n" {
		t.Fatalf("worktree should be based on current branch (scratch), got README %q", string(readme))
	}
	if branch := strings.TrimSpace(gitOutputForTest(t, response.CWD, "branch", "--show-current")); branch != "hef/feature" {
		t.Fatalf("worktree branch = %q, want hef/feature", branch)
	}
}

func TestRunJSONExplicitBaseErrorsWhenBranchExists(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("main\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")
	// A pre-existing branch sits at main (e.g. from a prior no-base run).
	runGit(t, repo, "branch", "hef/feature")
	// A distinct base branch carries different content.
	runGit(t, repo, "switch", "-c", "dev")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("dev\n"), 0o644); err != nil {
		t.Fatalf("write dev README: %v", err)
	}
	runGit(t, repo, "commit", "-am", "dev")
	runGit(t, repo, "switch", "main")

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("USER", "hef")
	t.Chdir(repo)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json", "--branch", "feature", "--base", "dev"}, &stdout, &stderr)
	if exitCode != protocol.ExitError {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitError, stderr.String(), stdout.String())
	}
	if !strings.Contains(stderr.String(), "already exists") || !strings.Contains(stderr.String(), "--base") {
		t.Fatalf("stderr should report the existing branch blocks --base, got %q", stderr.String())
	}
}

func TestRunJSONSwitchesToExistingBranchWorktree(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("USER", "hef")
	t.Chdir(repo)

	var firstStdout, firstStderr bytes.Buffer
	if exitCode := Run([]string{"--json", "--branch", "feature", "--base", "main"}, &firstStdout, &firstStderr); exitCode != protocol.ExitCD {
		t.Fatalf("first run exit = %d, want %d; stderr=%s", exitCode, protocol.ExitCD, firstStderr.String())
	}

	var secondStdout, secondStderr bytes.Buffer
	exitCode := Run([]string{"--json", "--branch", "feature", "--existing", "switch"}, &secondStdout, &secondStderr)
	if exitCode != protocol.ExitCD {
		t.Fatalf("second run exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitCD, secondStderr.String(), secondStdout.String())
	}

	var first, second protocol.Response
	if err := json.Unmarshal(firstStdout.Bytes(), &first); err != nil {
		t.Fatalf("unmarshal first response: %v", err)
	}
	if err := json.Unmarshal(secondStdout.Bytes(), &second); err != nil {
		t.Fatalf("unmarshal second response: %v", err)
	}
	if second.CWD != first.CWD {
		t.Fatalf("second CWD = %q, want first CWD %q", second.CWD, first.CWD)
	}
	if second.Message != "existing worktree" {
		t.Fatalf("Message = %q, want existing worktree", second.Message)
	}
}

func TestRunJSONCreatesWorktreeForExistingBranchWithoutWorktree(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")
	runGit(t, repo, "branch", "hef/feature")

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("USER", "hef")
	t.Chdir(repo)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json", "--branch", "feature", "--existing", "switch"}, &stdout, &stderr)
	if exitCode != protocol.ExitCD {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitCD, stderr.String(), stdout.String())
	}

	var response protocol.Response
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if _, err := os.Stat(filepath.Join(response.CWD, "README.md")); err != nil {
		t.Fatalf("existing branch worktree was not created: %v", err)
	}
	if branch := strings.TrimSpace(gitOutputForTest(t, response.CWD, "branch", "--show-current")); branch != "hef/feature" {
		t.Fatalf("worktree branch = %q, want hef/feature", branch)
	}
}

func TestRunJSONCreatesTimestampedVariantForExistingBranch(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")
	runGit(t, repo, "branch", "hef/feature")

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("USER", "hef")
	t.Chdir(repo)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json", "--branch", "feature", "--existing", "variant"}, &stdout, &stderr)
	if exitCode != protocol.ExitCD {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitCD, stderr.String(), stdout.String())
	}

	var response protocol.Response
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if !strings.Contains(response.CWD, filepath.Join("hef", "feature.")) {
		t.Fatalf("CWD = %q, want timestamped variant path", response.CWD)
	}

	branches := gitOutputForTest(t, repo, "branch", "--format=%(refname:short)")
	if !strings.Contains(branches, "hef/feature.") {
		t.Fatalf("branches should include timestamped variant, got:\n%s", branches)
	}
}

func TestRemoveCurrentWorktreeReturnsToMainAndRemovesWorktree(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")
	worktree := filepath.Join(tmp, "feature")
	runGit(t, repo, "worktree", "add", "-b", "hef/feature", worktree)

	t.Chdir(worktree)

	response, err := removeCurrentWorktree()
	if err != nil {
		t.Fatalf("removeCurrentWorktree returned error: %v", err)
	}
	if response.Action != protocol.ActionCD {
		t.Fatalf("Action = %q, want cd", response.Action)
	}
	if !sameFilesystemPath(response.CWD, repo) {
		t.Fatalf("CWD = %q, want main repo %q", response.CWD, repo)
	}
	if _, err := os.Stat(worktree); !os.IsNotExist(err) {
		t.Fatalf("worktree path should be removed, stat err=%v", err)
	}
	if cwd, err := os.Getwd(); err != nil || !sameFilesystemPath(cwd, repo) {
		t.Fatalf("process cwd = %q err=%v, want main repo %q", cwd, err, repo)
	}
}

func TestSwitchWorktreeReturnsCDForSelectedWorktree(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")
	worktree := filepath.Join(tmp, "feature")
	runGit(t, repo, "worktree", "add", "-b", "hef/feature", worktree)

	t.Chdir(repo)

	response, err := switchWorktree(worktree)
	if err != nil {
		t.Fatalf("switchWorktree returned error: %v", err)
	}
	if response.Action != protocol.ActionCD {
		t.Fatalf("Action = %q, want cd", response.Action)
	}
	if !sameFilesystemPath(response.CWD, worktree) {
		t.Fatalf("CWD = %q, want selected worktree %q", response.CWD, worktree)
	}
}

func TestRemoveSelectedOtherWorktreeLeavesCurrentDirectory(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")
	worktree := filepath.Join(tmp, "feature")
	runGit(t, repo, "worktree", "add", "-b", "hef/feature", worktree)

	t.Chdir(repo)

	response, err := removeWorktree(worktree)
	if err != nil {
		t.Fatalf("removeWorktree returned error: %v", err)
	}
	if response.Action != protocol.ActionNone {
		t.Fatalf("Action = %q, want none", response.Action)
	}
	if _, err := os.Stat(worktree); !os.IsNotExist(err) {
		t.Fatalf("worktree path should be removed, stat err=%v", err)
	}
	if cwd, err := os.Getwd(); err != nil || !sameFilesystemPath(cwd, repo) {
		t.Fatalf("process cwd = %q err=%v, want main repo %q", cwd, err, repo)
	}
}

func TestRemoveCurrentWorktreeRefusesMainWorktree(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	t.Chdir(repo)

	_, err := removeCurrentWorktree()
	if err == nil {
		t.Fatal("expected refusing main worktree error")
	}
	if !strings.Contains(err.Error(), "main worktree") {
		t.Fatalf("error = %v, want main worktree refusal", err)
	}
	if _, err := os.Stat(repo); err != nil {
		t.Fatalf("main repo should remain: %v", err)
	}
}

func TestRunJSONOrganizeReturnsDryRunPlan(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")
	runGit(t, repo, "worktree", "add", "-b", "hef/feature", filepath.Join(tmp, "feature"))

	t.Chdir(repo)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json", "organize"}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}

	output := stdout.String()
	if !strings.Contains(output, `"action":"none"`) {
		t.Fatalf("organize should not request cd, got %s", output)
	}
	if !strings.Contains(output, `"source"`) || !strings.Contains(output, `"destination"`) {
		t.Fatalf("organize should include dry-run items, got %s", output)
	}
	if !strings.Contains(output, filepath.Join("hef", "feature")) {
		t.Fatalf("organize should mirror branch path, got %s", output)
	}
}

func TestRunJSONOrganizeForceIncludesDirtyWorktreeWithConfirmation(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")
	dirtyWorktree := filepath.Join(tmp, "feature")
	runGit(t, repo, "worktree", "add", "-b", "hef/feature", dirtyWorktree)
	if err := os.WriteFile(filepath.Join(dirtyWorktree, "dirty.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatalf("write dirty file: %v", err)
	}

	t.Chdir(repo)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json", "--force", "organize"}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}

	output := stdout.String()
	if !strings.Contains(output, `"action":"move"`) {
		t.Fatalf("force organize should include move action, got %s", output)
	}
	if !strings.Contains(output, `"requiresConfirmation":true`) {
		t.Fatalf("force dirty move should require confirmation, got %s", output)
	}
}

func TestRunJSONOrganizeApplyMovesCleanWorktreeOnlyWithConfirmation(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")
	source := filepath.Join(tmp, "feature")
	runGit(t, repo, "worktree", "add", "-b", "hef/feature", source)

	t.Chdir(repo)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json", "--apply", "organize"}, &stdout, &stderr)
	if exitCode != protocol.ExitError {
		t.Fatalf("apply without confirmation exit = %d, want %d", exitCode, protocol.ExitError)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatalf("unconfirmed apply should leave source in place: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	exitCode = Run([]string{"--json", "--apply", "--confirm", "organize"}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("confirmed apply exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}
	destination := filepath.Join(tmp, "hef", "feature")
	if _, err := os.Stat(destination); err != nil {
		t.Fatalf("confirmed apply did not move worktree to %s: %v", destination, err)
	}
}

func TestRunJSONOrganizeForceApplyRequiresConfirmationForDirtyWorktree(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")
	source := filepath.Join(tmp, "feature")
	runGit(t, repo, "worktree", "add", "-b", "hef/feature", source)
	if err := os.WriteFile(filepath.Join(source, "dirty.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatalf("write dirty file: %v", err)
	}

	t.Chdir(repo)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json", "--force", "--apply", "organize"}, &stdout, &stderr)
	if exitCode != protocol.ExitError {
		t.Fatalf("force apply without confirmation exit = %d, want %d", exitCode, protocol.ExitError)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatalf("unconfirmed force apply should leave source in place: %v", err)
	}
	if !strings.Contains(stderr.String(), "confirmation") {
		t.Fatalf("stderr should mention confirmation, got %q", stderr.String())
	}
}

func TestRunSetupJSONInitCreatesLocalRepo(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"setup", "--json", "--init"}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		t.Fatalf("setup init did not create .git: %v", err)
	}
	if !strings.Contains(stdout.String(), `"action":"none"`) {
		t.Fatalf("setup init should emit no-op JSON response, got %s", stdout.String())
	}
}

func TestRunSetupJSONCloneClonesGenericRemoteIntoCurrentDirectory(t *testing.T) {
	tmp := t.TempDir()
	source := filepath.Join(tmp, "source")
	runGit(t, tmp, "init", source)
	runGit(t, source, "config", "user.email", "workon@example.test")
	runGit(t, source, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(source, "README.md"), []byte("source\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, source, "add", "README.md")
	runGit(t, source, "commit", "-m", "initial")

	dest := filepath.Join(tmp, "dest")
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatalf("mkdir dest: %v", err)
	}
	t.Chdir(dest)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"setup", "--json", "--clone", source}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}
	if _, err := os.Stat(filepath.Join(dest, "README.md")); err != nil {
		t.Fatalf("clone did not populate README: %v", err)
	}
}

func TestRunSetupJSONAttachAddsOriginRemote(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	remote := filepath.Join(t.TempDir(), "repo.git")
	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"setup", "--json", "--attach", remote}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}

	got := gitOutputForTest(t, dir, "remote", "get-url", "origin")
	if strings.TrimSpace(got) != remote {
		t.Fatalf("origin URL = %q, want %q", strings.TrimSpace(got), remote)
	}
}

func TestRunSetupJSONCreateHostedRepoUsesGitHubProvider(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}
	argsFile := filepath.Join(t.TempDir(), "gh-args")
	ghPath := filepath.Join(bin, "gh")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + argsFile + "\n"
	if err := os.WriteFile(ghPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake gh: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Chdir(dir)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"setup", "--json", "--create", "example"}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}

	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read fake gh args: %v", err)
	}
	if !strings.Contains(string(args), "repo\ncreate\nexample\n--private") {
		t.Fatalf("unexpected gh args:\n%s", string(args))
	}
}

func TestRunConfigJSONUpdatesBranchPrefix(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"config", "--json", "--branch-prefix", "team"}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}

	cfg, err := workonconfig.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.BranchPrefix != "team/" {
		t.Fatalf("BranchPrefix = %q, want team/", cfg.BranchPrefix)
	}
	output := stdout.String()
	if !strings.Contains(output, `"message":"updated config"`) {
		t.Fatalf("config command should report update, got %s", output)
	}
}

func TestRunConfigJSONStoresMainLayoutChoice(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	repo := filepath.Join(t.TempDir(), "repo")
	runGit(t, filepath.Dir(repo), "init", repo)
	t.Chdir(repo)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"config", "--json", "--main-layout", "dedicated"}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}

	cfg, err := workonconfig.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if len(cfg.MainLayouts) != 1 {
		t.Fatalf("MainLayouts = %#v, want one repo entry", cfg.MainLayouts)
	}
	for repoKey, layout := range cfg.MainLayouts {
		if !strings.HasSuffix(repoKey, "/repo") {
			t.Fatalf("repo key = %q, want repo path", repoKey)
		}
		if layout != workonconfig.MainLayoutDedicated {
			t.Fatalf("layout = %q, want %q", layout, workonconfig.MainLayoutDedicated)
		}
	}
}

func TestRunConfigJSONAppliesDedicatedMainLayoutWithConfirmation(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", repo)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(repo)

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"config", "--json", "--main-layout", "dedicated", "--apply", "--confirm"}, &stdout, &stderr)
	if exitCode != protocol.ExitCD {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitCD, stderr.String(), stdout.String())
	}

	realTmp, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		t.Fatalf("resolve temp dir: %v", err)
	}
	destination := filepath.Join(realTmp, "main")
	if _, err := os.Stat(destination); err != nil {
		t.Fatalf("dedicated main layout did not move repo to %s: %v", destination, err)
	}
	if _, err := os.Stat(repo); !os.IsNotExist(err) {
		t.Fatalf("old repo path should be gone, stat err=%v", err)
	}

	var response protocol.Response
	if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if response.Action != protocol.ActionCD || response.CWD != destination {
		t.Fatalf("response = %#v, want cd to %q", response, destination)
	}
}

func TestSummarizeWorktreesDetectsBaseBranch(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", "--initial-branch=main", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	write := func(content string) {
		if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte(content), 0o644); err != nil {
			t.Fatalf("write README: %v", err)
		}
	}
	write("main\n")
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "main")
	runGit(t, repo, "switch", "-c", "env/staging")
	write("dev\n")
	runGit(t, repo, "commit", "-am", "dev")
	runGit(t, repo, "switch", "-c", "hef/feature")
	write("feature\n")
	runGit(t, repo, "commit", "-am", "feature")
	runGit(t, repo, "switch", "main")
	runGit(t, repo, "worktree", "add", filepath.Join(tmp, "feature"), "hef/feature")

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("USER", "hef")
	t.Chdir(repo)

	worktrees, err := listWorktrees()
	if err != nil {
		t.Fatalf("listWorktrees: %v", err)
	}
	summaries := summarizeWorktrees(worktrees, false)

	var feature worktreeSummary
	for _, s := range summaries {
		if s.Branch == "hef/feature" {
			feature = s
		}
	}
	if feature.Branch != "hef/feature" {
		t.Fatalf("hef/feature worktree not summarized: %#v", summaries)
	}
	if feature.BaseBranch != "env/staging" {
		t.Fatalf("BaseBranch = %q, want env/staging", feature.BaseBranch)
	}
	if feature.BaseAhead != 1 || feature.BaseBehind != 0 {
		t.Fatalf("base counts = ahead %d behind %d, want ahead 1 behind 0", feature.BaseAhead, feature.BaseBehind)
	}
	if feature.Ahead != 2 || feature.Behind != 0 {
		t.Fatalf("main counts = ahead %d behind %d, want ahead 2 behind 0", feature.Ahead, feature.Behind)
	}

	help := removeWorktreeSummary(feature)
	if !strings.Contains(help, "Compared to env/staging: 1 ahead, 0 behind") {
		t.Fatalf("remove summary missing base comparison:\n%s", help)
	}
	if !strings.Contains(help, "Compared with main: 2 ahead, 0 behind") {
		t.Fatalf("remove summary missing main comparison:\n%s", help)
	}
	if strings.Index(help, "Compared to env/staging") >= strings.Index(help, "Compared with main") {
		t.Fatalf("base comparison should appear before main comparison:\n%s", help)
	}
}

func TestRunBranchesNoUpstreamShowsOriginAccountingDirtyAndPRState(t *testing.T) {
	tmp := t.TempDir()
	repo, _ := setupNoUpstreamRepo(t, tmp)
	installCountingGH(t, `[{"number":12,"state":"MERGED","mergedAt":"2026-06-30T12:00:00Z","closedAt":"2026-06-30T12:00:00Z","url":"https://github.example/pull/12","title":"local clean","headRefName":"local-clean"}]`)

	t.Chdir(repo)
	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"branches-no-upstream"}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}

	output := stdout.String()
	for _, want := range []string{
		"local-clean",
		"missing_origin=0",
		"pr=merged #12",
		"local-new",
		"missing_origin=1",
		"dirty-branch",
		"dirty=yes",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("branches output missing %q:\n%s", want, output)
		}
	}
}

func TestRunRemoveBranchesNoUpstreamRemovesOnlyCleanAccountedBranchesByDefault(t *testing.T) {
	tmp := t.TempDir()
	repo, dirtyWorktree := setupNoUpstreamRepo(t, tmp)
	installFakeGH(t, map[string]string{})

	t.Chdir(repo)
	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"remove-branches-no-upstream"}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}

	branches := gitOutputForTest(t, repo, "branch", "--format=%(refname:short)")
	if strings.Contains(branches, "local-clean") {
		t.Fatalf("local-clean should be removed, branches:\n%s", branches)
	}
	for _, want := range []string{"local-new", "dirty-branch"} {
		if !strings.Contains(branches, want) {
			t.Fatalf("%s should remain, branches:\n%s", want, branches)
		}
	}
	if _, err := os.Stat(dirtyWorktree); err != nil {
		t.Fatalf("dirty worktree should remain without --force: %v", err)
	}
	output := stdout.String()
	if !strings.Contains(output, "removed local-clean") || !strings.Contains(output, "skipped local-new") || !strings.Contains(output, "skipped dirty-branch") {
		t.Fatalf("remove output should describe remove and skips:\n%s", output)
	}
}

func TestRunRemoveBranchesNoUpstreamForceRemovesDirtyWorktreeButKeepsUnaccountedBranch(t *testing.T) {
	tmp := t.TempDir()
	repo, dirtyWorktree := setupNoUpstreamRepo(t, tmp)
	installFakeGH(t, map[string]string{})

	t.Chdir(repo)
	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--force", "remove-branches-no-upstream"}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}

	branches := gitOutputForTest(t, repo, "branch", "--format=%(refname:short)")
	for _, removed := range []string{"local-clean", "dirty-branch"} {
		if strings.Contains(branches, removed) {
			t.Fatalf("%s should be removed, branches:\n%s", removed, branches)
		}
	}
	if !strings.Contains(branches, "local-new") {
		t.Fatalf("local-new should remain because it has commits missing from origin, branches:\n%s", branches)
	}
	if _, err := os.Stat(dirtyWorktree); !os.IsNotExist(err) {
		t.Fatalf("dirty worktree should be removed with --force, stat err=%v", err)
	}
	if !strings.Contains(stdout.String(), "skipped local-new") {
		t.Fatalf("force output should explain unaccounted branch skip:\n%s", stdout.String())
	}
}

func TestRunBranchesNoUpstreamRequiresGH(t *testing.T) {
	tmp := t.TempDir()
	repo, _ := setupNoUpstreamRepo(t, tmp)
	installFailingGH(t)

	t.Chdir(repo)
	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"branches-no-upstream"}, &stdout, &stderr)
	if exitCode != protocol.ExitError {
		t.Fatalf("exit = %d, want %d; stdout=%s stderr=%s", exitCode, protocol.ExitError, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "gh") {
		t.Fatalf("stderr should mention gh requirement, got %q", stderr.String())
	}
}

func TestRunBranchesNoUpstreamWarnsAndContinuesWhenFetchFails(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", "--initial-branch=main", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("main\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")
	runGit(t, repo, "branch", "local-clean", "main")
	installFakeGH(t, map[string]string{})

	t.Chdir(repo)
	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"branches-no-upstream"}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}
	if !strings.Contains(stderr.String(), "warning: git fetch --prune origin failed") {
		t.Fatalf("stderr should warn about fetch fallback, got %q", stderr.String())
	}
	if !strings.Contains(stdout.String(), "local-clean") {
		t.Fatalf("stdout should still list local branches, got %q", stdout.String())
	}
}

func TestRunBranchesNoUpstreamBatchesPullRequestLookup(t *testing.T) {
	tmp := t.TempDir()
	repo, _ := setupNoUpstreamRepo(t, tmp)
	for _, branch := range []string{"extra-one", "extra-two", "extra-three"} {
		runGit(t, repo, "branch", branch, "main")
	}
	ghLog := installCountingGH(t, `[
{"number":12,"state":"MERGED","mergedAt":"2026-06-30T12:00:00Z","closedAt":"2026-06-30T12:00:00Z","url":"https://github.example/pull/12","title":"local clean","headRefName":"local-clean"}
]`)

	t.Chdir(repo)
	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"branches-no-upstream"}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}
	logBytes, err := os.ReadFile(ghLog)
	if err != nil {
		t.Fatalf("read gh log: %v", err)
	}
	calls := strings.Count(string(logBytes), "\n")
	if calls != 1 {
		t.Fatalf("gh should be called once for batched PR lookup, called %d times:\n%s", calls, string(logBytes))
	}
	if !strings.Contains(stdout.String(), "local-clean") || !strings.Contains(stdout.String(), "pr=merged #12") {
		t.Fatalf("stdout should include batched PR result for local-clean:\n%s", stdout.String())
	}
}

func TestRunBranchesNoUpstreamDoesNotProbeUpstreamPerBranch(t *testing.T) {
	tmp := t.TempDir()
	repo, _ := setupNoUpstreamRepo(t, tmp)
	for _, branch := range []string{"extra-one", "extra-two", "extra-three"} {
		runGit(t, repo, "branch", branch, "main")
	}
	installFakeGH(t, map[string]string{})
	gitLog := installCountingGit(t)

	t.Chdir(repo)
	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"branches-no-upstream"}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}
	logBytes, err := os.ReadFile(gitLog)
	if err != nil {
		t.Fatalf("read git log: %v", err)
	}
	log := string(logBytes)
	for _, forbidden := range []string{
		"rev-parse --abbrev-ref --symbolic-full-name",
		"config --get branch.",
	} {
		if strings.Contains(log, forbidden) {
			t.Fatalf("git upstream state should be batched, found %q in:\n%s", forbidden, log)
		}
	}
}

func installFailingGH(t *testing.T) {
	t.Helper()
	binDir := t.TempDir()
	ghPath := filepath.Join(binDir, "gh")
	script := "#!/bin/sh\nprintf 'gh auth failed\\n' >&2\nexit 1\n"
	if err := os.WriteFile(ghPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write failing gh: %v", err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func installCountingGH(t *testing.T, response string) string {
	t.Helper()
	binDir := t.TempDir()
	logPath := filepath.Join(binDir, "gh.log")
	ghPath := filepath.Join(binDir, "gh")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$*\" >> %s\nprintf '%%s\\n' '%s'\n", shellQuote(logPath), response)
	if err := os.WriteFile(ghPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write counting gh: %v", err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logPath
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func installCountingGit(t *testing.T) string {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("find git: %v", err)
	}
	binDir := t.TempDir()
	logPath := filepath.Join(binDir, "git.log")
	gitPath := filepath.Join(binDir, "git")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$*\" >> %s\nexec %s \"$@\"\n", shellQuote(logPath), shellQuote(realGit))
	if err := os.WriteFile(gitPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write counting git: %v", err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logPath
}

func setupNoUpstreamRepo(t *testing.T, tmp string) (string, string) {
	t.Helper()
	origin := filepath.Join(tmp, "origin.git")
	repo := filepath.Join(tmp, "repo")
	runGit(t, tmp, "init", "--bare", origin)
	runGit(t, tmp, "init", "--initial-branch=main", repo)
	runGit(t, repo, "config", "user.email", "workon@example.test")
	runGit(t, repo, "config", "user.name", "Workon Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("main\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repo, "add", "README.md")
	runGit(t, repo, "commit", "-m", "initial")
	runGit(t, repo, "remote", "add", "origin", origin)
	runGit(t, repo, "push", "-u", "origin", "main")
	runGit(t, repo, "branch", "--unset-upstream", "main")
	runGit(t, repo, "branch", "local-clean", "main")
	runGit(t, repo, "switch", "-c", "local-new")
	if err := os.WriteFile(filepath.Join(repo, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatalf("write new file: %v", err)
	}
	runGit(t, repo, "add", "new.txt")
	runGit(t, repo, "commit", "-m", "local new")
	runGit(t, repo, "switch", "main")
	dirtyWorktree := filepath.Join(tmp, "dirty-worktree")
	runGit(t, repo, "worktree", "add", "-b", "dirty-branch", dirtyWorktree, "main")
	if err := os.WriteFile(filepath.Join(dirtyWorktree, "dirty.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatalf("write dirty file: %v", err)
	}
	return repo, dirtyWorktree
}

func installFakeGH(t *testing.T, responses map[string]string) {
	t.Helper()
	binDir := t.TempDir()
	ghPath := filepath.Join(binDir, "gh")
	var cases strings.Builder
	for branch, response := range responses {
		fmt.Fprintf(&cases, "\t%s) printf '%%s\\n' '%s'; exit 0 ;;\n", branch, response)
	}
	script := "#!/bin/sh\nhead=''\nwhile [ \"$#\" -gt 0 ]; do\n  if [ \"$1\" = '--head' ]; then\n    shift\n    head=\"$1\"\n  fi\n  shift || break\ndone\ncase \"$head\" in\n" + cases.String() + "\t*) printf '[]\\n'; exit 0 ;;\nesac\n"
	if err := os.WriteFile(ghPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake gh: %v", err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = dir
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(output))
	}
}

func gitOutputForTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = dir
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(output))
	}
	return string(output)
}

func writeWorkonConfig(t *testing.T, configJSON string) {
	t.Helper()
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		t.Fatal("XDG_CONFIG_HOME not set")
	}
	dir := filepath.Join(configHome, "workon")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(configJSON), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}
