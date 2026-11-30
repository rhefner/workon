package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/rhefner/workon/internal/protocol"
	"github.com/rhefner/workon/internal/provider"
	"github.com/rhefner/workon/internal/ui"
)

func TestRunAcceptsOnlyDesignedCommandSurface(t *testing.T) {
	oldRunInteractive := runInteractive
	defer func() { runInteractive = oldRunInteractive }()
	runInteractive = func(ui.Mode) error { return nil }

	for _, args := range [][]string{
		{},
		{"setup"},
		{"organize"},
		{"config"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			exitCode := Run(args, &stdout, &stderr)
			if exitCode != protocol.ExitOK {
				t.Fatalf("Run(%v) exit = %d, want %d; stderr=%s", args, exitCode, protocol.ExitOK, stderr.String())
			}
		})
	}
}

func TestRunRejectsMultipleUnknownArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"feature", "extra"}, &stdout, &stderr)

	if exitCode != protocol.ExitError {
		t.Fatalf("exit = %d, want %d", exitCode, protocol.ExitError)
	}
	if !strings.Contains(stderr.String(), "unexpected arguments") {
		t.Fatalf("stderr should explain unexpected arguments, got %q", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout should be empty on command error, got %q", stdout.String())
	}
}

func TestRunHelpIsUserFacingAndSuccessful(t *testing.T) {
	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"-h"}, &stdout, &stderr)

	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s", exitCode, protocol.ExitOK, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout should be empty for help, got %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "Usage: workon") {
		t.Fatalf("stderr should contain user-facing usage, got %q", stderr.String())
	}
	if strings.Contains(stderr.String(), "json-wrapper") {
		t.Fatalf("help should not expose wrapper internals, got %q", stderr.String())
	}
}

func TestRunJSONModeEmitsProtocolResponse(t *testing.T) {
	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json"}, &stdout, &stderr)

	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s", exitCode, protocol.ExitOK, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"version":1`) {
		t.Fatalf("stdout should contain protocol JSON, got %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), `"action":"none"`) {
		t.Fatalf("stdout should contain no-op action, got %q", stdout.String())
	}
}

func TestRunJSONWrapperLaunchesInteractiveAndEmitsProtocolResponse(t *testing.T) {
	oldRunInteractiveJSON := runInteractiveJSON
	defer func() { runInteractiveJSON = oldRunInteractiveJSON }()

	var got ui.Mode
	runInteractiveJSON = func(mode ui.Mode) (protocol.Response, error) {
		got = mode
		return protocol.Response{
			Version: protocol.Version,
			Action:  protocol.ActionCD,
			CWD:     "/tmp/worktree",
			Message: "created worktree",
		}, nil
	}

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json-wrapper"}, &stdout, &stderr)

	if exitCode != protocol.ExitCD {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitCD, stderr.String(), stdout.String())
	}
	if got != ui.ModeDaily {
		t.Fatalf("interactive mode = %q, want daily", got)
	}
	if !strings.Contains(stdout.String(), `"action":"cd"`) || !strings.Contains(stdout.String(), `"cwd":"/tmp/worktree"`) {
		t.Fatalf("stdout should contain cd protocol response, got %q", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("wrapper path should not print post-success status, got %q", stderr.String())
	}
}

func TestRunDefaultsToSetupOutsideGitRepository(t *testing.T) {
	oldRunInteractive := runInteractive
	defer func() { runInteractive = oldRunInteractive }()

	var got ui.Mode
	runInteractive = func(mode ui.Mode) error {
		got = mode
		return nil
	}

	t.Chdir(t.TempDir())

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s", exitCode, protocol.ExitOK, stderr.String())
	}
	if got != ui.ModeSetup {
		t.Fatalf("mode = %q, want setup", got)
	}
}

func TestRunJSONWrapperDefaultsToSetupOutsideGitRepository(t *testing.T) {
	oldRunInteractiveJSON := runInteractiveJSON
	defer func() { runInteractiveJSON = oldRunInteractiveJSON }()

	var got ui.Mode
	runInteractiveJSON = func(mode ui.Mode) (protocol.Response, error) {
		got = mode
		return protocol.Response{Version: protocol.Version, Action: protocol.ActionNone}, nil
	}

	t.Chdir(t.TempDir())

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"--json-wrapper"}, &stdout, &stderr)
	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s stdout=%s", exitCode, protocol.ExitOK, stderr.String(), stdout.String())
	}
	if got != ui.ModeSetup {
		t.Fatalf("mode = %q, want setup", got)
	}
}

func TestRunInteractiveLaunchesBubbleTeaForCommands(t *testing.T) {
	oldRunInteractive := runInteractive
	defer func() { runInteractive = oldRunInteractive }()

	var got ui.Mode
	runInteractive = func(mode ui.Mode) error {
		got = mode
		return nil
	}

	var stdout, stderr bytes.Buffer
	exitCode := Run([]string{"organize"}, &stdout, &stderr)

	if exitCode != protocol.ExitOK {
		t.Fatalf("exit = %d, want %d; stderr=%s", exitCode, protocol.ExitOK, stderr.String())
	}
	if got != ui.ModeOrganize {
		t.Fatalf("interactive mode = %q, want %q", got, ui.ModeOrganize)
	}
	if stdout.Len() != 0 {
		t.Fatalf("interactive path should not write protocol stdout, got %q", stdout.String())
	}
}

func TestInteractiveActionHandlerDispatchesExistingOperations(t *testing.T) {
	oldActionHandlers := interactiveActionHandlers
	defer func() { interactiveActionHandlers = oldActionHandlers }()

	var called []ui.ActionID
	interactiveActionHandlers = map[ui.ActionID]func() (protocol.Response, error){
		ui.ActionOrganizeDryRun: func() (protocol.Response, error) {
			called = append(called, ui.ActionOrganizeDryRun)
			return protocol.Response{Version: protocol.Version, Action: protocol.ActionNone, Message: "dry run result"}, nil
		},
	}

	handler := newInteractiveActionHandler(io.Discard)
	result, err := handler(ui.ActionRequest{Action: ui.ActionOrganizeDryRun})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if result != "dry run result" {
		t.Fatalf("handler result = %q, want dry run result", result)
	}
	if len(called) != 1 || called[0] != ui.ActionOrganizeDryRun {
		t.Fatalf("called actions = %#v, want organize dry-run", called)
	}
}

func TestDailyMenuCollapsesNoUpstreamActionsIntoListPrunable(t *testing.T) {
	items := interactiveItemsForMode(ui.ModeDaily)
	item, found := findItemByLabel(items, "List Prunable")
	if !found {
		t.Fatalf("daily menu missing List Prunable in %#v", items)
	}
	if item.LoadSelect == nil {
		t.Fatal("List Prunable should open a multi-select branch selector")
	}
	for _, oldLabel := range []string{
		"List branches with no upstream",
		"Remove branches with no upstream",
		"Force remove branches with no upstream",
	} {
		if _, found := findItemByLabel(items, oldLabel); found {
			t.Fatalf("daily menu should not expose old no-upstream action %q", oldLabel)
		}
	}
}

func TestPrunableBranchSelectOptionsUseIconsAndStatTokens(t *testing.T) {
	branches := []noUpstreamBranch{
		{
			Name:          "hef/feature",
			Upstream:      "origin/hef/feature",
			UpstreamState: "gone",
			WorktreePath:  "/repo/hef/feature",
			Dirty:         true,
			MissingOrigin: 2,
			PR:            prInfo{Number: 123, State: "merged", Title: "Add feature"},
		},
	}
	options := selectOptionsForPrunableBranches(branches)
	if len(options) != 1 {
		t.Fatalf("options = %#v, want one", options)
	}
	option := options[0]
	if option.Value != "hef/feature" {
		t.Fatalf("option value = %q, want branch name", option.Value)
	}
	for _, want := range []string{"hef/feature", "×", "✎", "⌂", "↑2", "#123", "merged"} {
		if !strings.Contains(option.Label, want) {
			t.Fatalf("option label missing %q:\n%s", want, option.Label)
		}
	}
	if strings.Contains(option.Label, "upstream=none") || strings.Contains(option.Label, "upstream=gone") {
		t.Fatalf("option label should use icons instead of raw upstream text: %s", option.Label)
	}
	for _, want := range []string{"dirty", "worktree", "missing", "missing:2", "pr", "pr:123", "merged", "gone", "upstream-gone"} {
		if !containsString(option.Tokens, want) {
			t.Fatalf("option tokens missing %q: %#v", want, option.Tokens)
		}
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func findItemByLabel(items []ui.Item, label string) (ui.Item, bool) {
	for _, item := range items {
		if item.Label == label {
			return item, true
		}
	}
	return ui.Item{}, false
}

func TestInteractiveNoUpstreamActionsAreRegistered(t *testing.T) {
	for _, action := range []ui.ActionID{
		ui.ActionDailyBranchesNoUpstream,
		ui.ActionDailyRemoveBranchesNoUpstream,
		ui.ActionDailyForceRemoveBranchesNoUpstream,
	} {
		if _, ok := interactiveActionHandlers[action]; !ok {
			t.Fatalf("interactive action %q is not registered", action)
		}
	}
}

func TestInteractiveActionHandlerDispatchesPayloadActions(t *testing.T) {
	oldHandlers := interactivePayloadHandlers
	defer func() { interactivePayloadHandlers = oldHandlers }()

	var got ui.ActionRequest
	interactivePayloadHandlers = map[ui.ActionID]func(string) (protocol.Response, error){
		ui.ActionSetupClone: func(value string) (protocol.Response, error) {
			got = ui.ActionRequest{Action: ui.ActionSetupClone, Value: value}
			return protocol.Response{Version: protocol.Version, Action: protocol.ActionNone, Message: "cloned repository"}, nil
		},
	}

	handler := newInteractiveActionHandler(io.Discard)
	if _, err := handler(ui.ActionRequest{Action: ui.ActionSetupClone, Value: "https://example.test/repo.git"}); err != nil {
		t.Fatalf("handler returned error: %v", err)
	}

	if got.Action != ui.ActionSetupClone || got.Value != "https://example.test/repo.git" {
		t.Fatalf("payload dispatch = %#v", got)
	}
}

func TestWriteInteractiveResponseDoesNotPrintShellCDCommand(t *testing.T) {
	var output bytes.Buffer
	writeInteractiveResponse(&output, protocol.Response{
		Version: protocol.Version,
		Action:  protocol.ActionCD,
		CWD:     "/tmp/worktree",
		Message: "created worktree",
	})

	if strings.Contains(output.String(), "\ncd ") {
		t.Fatalf("direct interactive output should not print a shell cd command, got %q", output.String())
	}
	if !strings.Contains(output.String(), "created worktree at /tmp/worktree") {
		t.Fatalf("direct interactive output should include worktree path, got %q", output.String())
	}
	if !strings.Contains(output.String(), "reload your shell") {
		t.Fatalf("direct interactive output should explain stale wrapper recovery, got %q", output.String())
	}
}

func TestParseProviderUsernamePayload(t *testing.T) {
	providerName, username, err := parseProviderUsername("github=rhefner")
	if err != nil {
		t.Fatalf("parseProviderUsername returned error: %v", err)
	}
	if providerName != "github" || username != "rhefner" {
		t.Fatalf("provider=%q username=%q", providerName, username)
	}

	if _, _, err := parseProviderUsername("github"); err == nil {
		t.Fatal("expected missing equals error")
	}
}

func TestParseBranchBasePayload(t *testing.T) {
	slug, base, err := parseBranchBase("feature main")
	if err != nil {
		t.Fatalf("parseBranchBase returned error: %v", err)
	}
	if slug != "feature" || base != "main" {
		t.Fatalf("slug=%q base=%q", slug, base)
	}

	if _, _, err := parseBranchBase("feature"); err == nil {
		t.Fatal("expected missing base error")
	}
}

func TestParseHostedCreatePayloadDefaultsPrivateAndAllowsPublic(t *testing.T) {
	name, visibility, err := parseHostedCreate("example")
	if err != nil {
		t.Fatalf("parseHostedCreate returned error: %v", err)
	}
	if name != "example" || visibility != string(provider.VisibilityPrivate) {
		t.Fatalf("name=%q visibility=%q", name, visibility)
	}

	name, visibility, err = parseHostedCreate("example public")
	if err != nil {
		t.Fatalf("parseHostedCreate public returned error: %v", err)
	}
	if name != "example" || visibility != string(provider.VisibilityPublic) {
		t.Fatalf("name=%q visibility=%q", name, visibility)
	}

	if _, _, err := parseHostedCreate("example internal"); err == nil {
		t.Fatal("expected invalid visibility error")
	}
}

func TestWorktreeRemovePickerItemRequiresConfirmationAndShowsSummary(t *testing.T) {
	item := pickerItemForWorktree(
		worktreePickerRequest{
			Worktree: worktreeSummary{
				Path:   "/repo/feature",
				Branch: "hef/feature",
				Ahead:  2,
				Behind: 1,
				Dirty:  true,
			},
			Action: ui.ActionDailyRemoveWorktree,
			Index:  1,
		},
	)

	if !item.Confirm {
		t.Fatal("remove picker item should require confirmation")
	}
	for _, want := range []string{"/repo/feature", "hef/feature", "2 ahead", "1 behind", "dirty"} {
		if !strings.Contains(item.Help, want) {
			t.Fatalf("remove picker help missing %q:\n%s", want, item.Help)
		}
	}
}

func TestRemoveWorktreeSummaryShowsBaseComparisonBeforeMain(t *testing.T) {
	help := removeWorktreeSummary(worktreeSummary{
		Path:       "/repo/feature",
		Branch:     "hef/feature",
		Ahead:      3,
		Behind:     1,
		Dirty:      false,
		BaseBranch: "env/staging",
		BaseAhead:  2,
		BaseBehind: 0,
	})

	baseLine := "Compared to env/staging: 2 ahead, 0 behind"
	mainLine := "Compared with main: 3 ahead, 1 behind"
	if !strings.Contains(help, baseLine) {
		t.Fatalf("help missing base line %q:\n%s", baseLine, help)
	}
	if !strings.Contains(help, mainLine) {
		t.Fatalf("help missing main line %q:\n%s", mainLine, help)
	}
	if strings.Index(help, baseLine) >= strings.Index(help, mainLine) {
		t.Fatalf("base line should appear before main line:\n%s", help)
	}
}

func TestRemoveWorktreeSummaryOmitsBaseLineWhenNoBase(t *testing.T) {
	help := removeWorktreeSummary(worktreeSummary{
		Path:   "/repo/feature",
		Branch: "hef/feature",
		Ahead:  2,
		Behind: 1,
		Dirty:  true,
	})
	if strings.Contains(help, "Compared to ") {
		t.Fatalf("help should omit base line when no base detected:\n%s", help)
	}
	if !strings.Contains(help, "Compared with main: 2 ahead, 1 behind") {
		t.Fatalf("help should still show main comparison:\n%s", help)
	}
}

func TestWorktreePickerMarksCurrentWorktree(t *testing.T) {
	item := pickerItemForWorktree(
		worktreePickerRequest{
			Worktree: worktreeSummary{
				Path:    "/repo/feature",
				Branch:  "hef/feature",
				Current: true,
			},
			Action: ui.ActionDailySwitchWorktree,
			Index:  1,
		},
	)

	if !strings.Contains(item.Label, "*") {
		t.Fatalf("current worktree label should include marker, got %q", item.Label)
	}
	if !strings.Contains(item.Help, "current worktree") {
		t.Fatalf("current worktree help should explain marker, got %q", item.Help)
	}
}
