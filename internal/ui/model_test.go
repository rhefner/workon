package ui

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

var errTestAction = errors.New("test action failed")

func TestModelImplementsBubbleTeaModel(t *testing.T) {
	var model tea.Model = NewModel(Options{Title: "workon"})

	if got := model.Init(); got != nil {
		t.Fatalf("Init() = %#v, want nil command", got)
	}
	if view := model.View(); !strings.Contains(view, "workon") {
		t.Fatalf("View() should include title, got %q", view)
	}
}

func TestModelShowsCommandSpecificActions(t *testing.T) {
	tests := []struct {
		name string
		mode Mode
		want []string
	}{
		{name: "daily", mode: ModeDaily, want: []string{"Create worktree", "Create worktree from base branch", "Switch worktree", "Remove worktree"}},
		{name: "setup", mode: ModeSetup, want: []string{"Initialize local repo", "Clone generic Git remote", "Create GitHub repo"}},
		{name: "organize", mode: ModeOrganize, want: []string{"Dry-run worktree organization", "Include dirty worktrees in dry-run"}},
		{name: "config", mode: ModeConfig, want: []string{"Branch prefix", "Provider usernames", "Main worktree layout", "Default base branch"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			model := NewModel(Options{Title: "workon", Mode: test.mode})
			view := model.View()
			for _, want := range test.want {
				if !strings.Contains(view, want) {
					t.Fatalf("View() missing %q:\n%s", want, view)
				}
			}
		})
	}
}

func TestModelShowsHelpForSelectedAction(t *testing.T) {
	model := NewModel(Options{Title: "workon", Mode: ModeDaily})

	view := model.View()
	if !strings.Contains(view, "Create or switch to a sibling worktree for branch slug.") {
		t.Fatalf("View() should show selected action help, got:\n%s", view)
	}

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyDown})
	view = updated.(Model).View()
	if !strings.Contains(view, "Create a sibling worktree from explicit base branch.") {
		t.Fatalf("View() should update selected action help, got:\n%s", view)
	}

	updated, _ = updated.(Model).Update(tea.KeyMsg{Type: tea.KeyDown})
	view = updated.(Model).View()
	if !strings.Contains(view, "Choose existing worktree and change to it.") {
		t.Fatalf("View() should show switch action help, got:\n%s", view)
	}
}

func TestModelUsesConfiguredRendererForStyles(t *testing.T) {
	renderer := lipgloss.NewRenderer(&bytes.Buffer{})
	renderer.SetColorProfile(termenv.TrueColor)

	view := NewModel(Options{Title: "workon", Mode: ModeDaily, Renderer: renderer}).View()
	if !strings.Contains(view, "\x1b[") {
		t.Fatalf("View() should include ANSI styling from configured renderer, got %q", view)
	}
}

func TestEveryMenuItemHasHelp(t *testing.T) {
	for _, mode := range []Mode{ModeDaily, ModeSetup, ModeOrganize, ModeConfig} {
		t.Run(string(mode), func(t *testing.T) {
			for _, item := range itemsForMode(mode) {
				if strings.TrimSpace(item.Help) == "" {
					t.Fatalf("%s item %q is missing help text", mode, item.Label)
				}
			}
		})
	}
}

func TestDefaultMenuOmitsConfigActions(t *testing.T) {
	view := NewModel(Options{Title: "workon", Mode: ModeDaily}).View()
	for _, unwanted := range []string{"Branch prefix", "Main worktree layout"} {
		if strings.Contains(view, unwanted) {
			t.Fatalf("default menu should omit %q:\n%s", unwanted, view)
		}
	}
}

func TestModelOpensPickerChildrenAndRunsSelectedChild(t *testing.T) {
	var selected ActionRequest
	model := NewModel(Options{
		Title: "workon",
		Items: []Item{
			{
				Label: "Switch worktree",
				Help:  "Choose a worktree.",
				Children: []Item{
					{Label: "main", Action: ActionDailySwitchWorktree, Value: "/repo/main", Help: "Switch to /repo/main."},
					{Label: "feature", Action: ActionDailySwitchWorktree, Value: "/repo/feature", Help: "Switch to /repo/feature."},
				},
			},
		},
		Handler: func(request ActionRequest) (string, error) {
			selected = request
			return "", nil
		},
	})

	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	picker := updated.(Model)
	if cmd != nil {
		t.Fatal("opening picker should not quit")
	}
	if len(picker.Items) != 2 || picker.Items[0].Label != "main" {
		t.Fatalf("picker items = %#v", picker.Items)
	}

	updated, _ = picker.Update(tea.KeyMsg{Type: tea.KeyDown})
	updated, cmd = updated.(Model).Update(tea.KeyMsg{Type: tea.KeyEnter})
	after := updated.(Model)
	if selected.Action != ActionDailySwitchWorktree || selected.Value != "/repo/feature" {
		t.Fatalf("selected = %#v, want feature switch", selected)
	}
	if !after.Quitting || cmd == nil {
		t.Fatal("successful picker selection should quit")
	}
}

func TestModelLazyLoadsPickerChildrenAndRunsSelectedChild(t *testing.T) {
	var selected ActionRequest
	loads := 0
	model := NewModel(Options{
		Title: "workon",
		Items: []Item{
			{
				Label: "List branches with no upstream",
				Help:  "Choose a branch.",
				LoadChildren: func() ([]Item, error) {
					loads++
					return []Item{
						{Label: "hef/one", Action: ActionDailyBranchesNoUpstream, Value: "hef/one", Help: "Show hef/one."},
						{Label: "hef/two", Action: ActionDailyBranchesNoUpstream, Value: "hef/two", Help: "Show hef/two."},
					}, nil
				},
			},
		},
		Handler: func(request ActionRequest) (string, error) {
			selected = request
			return "details", nil
		},
	})
	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	picker := updated.(Model)
	if cmd != nil {
		t.Fatal("opening lazy picker should not quit")
	}
	if loads != 1 {
		t.Fatalf("loads = %d, want 1", loads)
	}
	if len(picker.Items) != 2 || picker.Items[0].Label != "hef/one" {
		t.Fatalf("picker items = %#v", picker.Items)
	}
	updated, _ = picker.Update(tea.KeyMsg{Type: tea.KeyDown})
	updated, cmd = updated.(Model).Update(tea.KeyMsg{Type: tea.KeyEnter})
	after := updated.(Model)
	if selected.Action != ActionDailyBranchesNoUpstream || selected.Value != "hef/two" {
		t.Fatalf("selected = %#v, want hef/two branch details", selected)
	}
	if after.Quitting || cmd != nil {
		t.Fatal("branch detail action should stay open")
	}
	if after.Result != "details" {
		t.Fatalf("result = %q, want details", after.Result)
	}
}

func TestModelSelectListFiltersMultiSelectsAndConfirms(t *testing.T) {
	var selected ActionRequest
	model := NewModel(Options{
		Title: "workon",
		Items: []Item{
			{
				Label: "List Prunable",
				Help:  "Choose branches.",
				LoadSelect: func() (SelectList, error) {
					return SelectList{
						Title:        "Prunable branches",
						Action:       ActionDailyRemoveBranchesNoUpstream,
						Legend:       "Legend: ! dirty",
						ConfirmLabel: "Remove selected branches?",
						Options: []SelectOption{
							{Label: "hef/one ! ↑2", Value: "hef/one", Tokens: []string{"dirty", "missing:2"}},
							{Label: "hef/two", Value: "hef/two", Tokens: []string{"clean", "missing:0"}},
						},
					}, nil
				},
			},
		},
		Handler: func(request ActionRequest) (string, error) {
			selected = request
			return "removed", nil
		},
	})

	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	selector := updated.(Model)
	if cmd != nil || !selector.Selecting {
		t.Fatalf("opening select list should stay in selector, cmd=%v model=%#v", cmd, selector)
	}
	if !strings.Contains(selector.View(), "Legend: ! dirty") {
		t.Fatalf("selector view missing legend:\n%s", selector.View())
	}

	updated, _ = selector.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	filtering := updated.(Model)
	updated, _ = filtering.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("dirty")})
	filtering = updated.(Model)
	updated, _ = filtering.Update(tea.KeyMsg{Type: tea.KeyEnter})
	selector = updated.(Model)
	view := selector.View()
	if !strings.Contains(view, "hef/one") || strings.Contains(view, "hef/two") {
		t.Fatalf("dirty filter view =\n%s", view)
	}

	updated, _ = selector.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	selector = updated.(Model)
	updated, _ = selector.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	selector = updated.(Model)
	updated, _ = selector.Update(tea.KeyMsg{Type: tea.KeyDown})
	updated, _ = updated.(Model).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	selector = updated.(Model)
	updated, _ = selector.Update(tea.KeyMsg{Type: tea.KeyEnter})
	confirming := updated.(Model)
	if !confirming.Confirming {
		t.Fatalf("enter should open confirmation, model=%#v", confirming)
	}
	updated, cmd = confirming.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	after := updated.(Model)
	if cmd != nil || after.Quitting {
		t.Fatalf("confirmed stay-open action should not quit, cmd=%v model=%#v", cmd, after)
	}
	if selected.Action != ActionDailyRemoveBranchesNoUpstream || selected.Value != "hef/one\nhef/two" {
		t.Fatalf("selected = %#v, want both selected branches", selected)
	}
	if after.Result != "removed" {
		t.Fatalf("result = %q, want removed", after.Result)
	}
}

func TestModelEscReturnsFromPickerChildren(t *testing.T) {
	model := NewModel(Options{
		Title: "workon",
		Items: []Item{
			{Label: "Switch worktree", Children: []Item{{Label: "main", Action: ActionDailySwitchWorktree, Value: "/repo/main", Help: "Switch."}}, Help: "Choose."},
		},
	})

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	picker := updated.(Model)
	updated, cmd := picker.Update(tea.KeyMsg{Type: tea.KeyEsc})
	after := updated.(Model)
	if cmd != nil {
		t.Fatal("esc from picker should not quit")
	}
	if len(after.Items) != 1 || after.Items[0].Label != "Switch worktree" {
		t.Fatalf("after esc items = %#v", after.Items)
	}
}

func TestModelOpensEmptyPickerChildren(t *testing.T) {
	model := NewModel(Options{
		Title: "workon",
		Items: []Item{
			{Label: "Remove worktree", Children: []Item{}, Help: "Choose."},
		},
		Handler: func(request ActionRequest) (string, error) {
			t.Fatalf("handler should not run for empty picker parent: %#v", request)
			return "", nil
		},
	})

	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	picker := updated.(Model)
	if cmd != nil {
		t.Fatal("opening empty picker should not quit")
	}
	if picker.Quitting {
		t.Fatal("opening empty picker should not quit model")
	}
	if len(picker.Items) != 0 {
		t.Fatalf("picker items = %#v, want empty", picker.Items)
	}
}

func TestModelRequiresConfirmationBeforeRunningDestructiveAction(t *testing.T) {
	var selected ActionRequest
	model := NewModel(Options{
		Title: "workon",
		Items: []Item{
			{
				Label: "Remove worktree",
				Help:  "Choose a worktree.",
				Children: []Item{
					{
						Label:   "feature",
						Action:  ActionDailyRemoveWorktree,
						Value:   "/repo/feature",
						Help:    "Branch: feature\nCompared with main: 1 ahead, 0 behind.",
						Confirm: true,
					},
				},
			},
		},
		Handler: func(request ActionRequest) (string, error) {
			selected = request
			return "", nil
		},
	})

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updated, cmd := updated.(Model).Update(tea.KeyMsg{Type: tea.KeyEnter})
	confirming := updated.(Model)
	if cmd != nil {
		t.Fatal("opening confirmation should not quit")
	}
	if !confirming.Confirming {
		t.Fatal("remove selection should open confirmation")
	}
	if selected.Action != "" {
		t.Fatalf("handler should not run before confirmation, got %#v", selected)
	}
	if !strings.Contains(confirming.View(), "Press y to confirm. Esc cancels.") {
		t.Fatalf("confirmation view missing prompt:\n%s", confirming.View())
	}

	updated, cmd = confirming.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	after := updated.(Model)
	if selected.Action != ActionDailyRemoveWorktree || selected.Value != "/repo/feature" {
		t.Fatalf("selected = %#v, want remove feature", selected)
	}
	if !after.Quitting || cmd == nil {
		t.Fatal("confirmed remove should quit")
	}
}

func TestModelUsesGenericConfirmationText(t *testing.T) {
	model := NewModel(Options{
		Title: "workon",
		Items: []Item{{
			Label:   "Remove branches with no upstream",
			Action:  ActionDailyRemoveBranchesNoUpstream,
			Help:    "Remove clean no-upstream branches.",
			Confirm: true,
		}},
		Handler: func(request ActionRequest) (string, error) {
			t.Fatalf("handler should not run before confirmation: %#v", request)
			return "", nil
		},
	})

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	view := updated.(Model).View()
	if !strings.Contains(view, "Press y to confirm. Esc cancels.") {
		t.Fatalf("confirmation view should use generic text, got:\n%s", view)
	}
	if strings.Contains(view, "remove this worktree") {
		t.Fatalf("confirmation view should not mention worktree-specific copy:\n%s", view)
	}
}

func TestModelDoesNotShowModeLabel(t *testing.T) {
	for _, mode := range []Mode{ModeDaily, ModeSetup, ModeOrganize, ModeConfig} {
		t.Run(string(mode), func(t *testing.T) {
			view := NewModel(Options{Title: "workon", Mode: mode}).View()
			if strings.Contains(view, string(mode)+" mode") {
				t.Fatalf("View() should omit mode label, got:\n%s", view)
			}
		})
	}
}

func TestModelSupportsNavigationAndQuit(t *testing.T) {
	model := NewModel(Options{Title: "workon", Mode: ModeDaily})

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyDown})
	navigated := updated.(Model)
	if navigated.Cursor != 1 {
		t.Fatalf("Cursor after down = %d, want 1", navigated.Cursor)
	}

	updated, cmd := navigated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	quitModel := updated.(Model)
	if !quitModel.Quitting {
		t.Fatal("q should mark model as quitting")
	}
	if cmd == nil {
		t.Fatal("q should return tea.Quit command")
	}
}

func TestModelEnterRunsSelectedAction(t *testing.T) {
	var selected ActionRequest
	model := NewModel(Options{
		Title: "workon",
		Mode:  ModeDaily,
		Handler: func(request ActionRequest) (string, error) {
			selected = request
			return "", nil
		},
	})

	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	after := updated.(Model)

	if !after.Prompting {
		t.Fatal("create worktree should prompt for a branch slug")
	}
	if selected.Action != "" {
		t.Fatalf("handler should not run before prompt submit, got %#v", selected)
	}
	if cmd == nil {
		t.Fatal("opening a prompt should return a text input command")
	}

	updated, _ = after.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("feature")})
	updated, cmd = updated.(Model).Update(tea.KeyMsg{Type: tea.KeyEnter})
	after = updated.(Model)

	if selected.Action != ActionDailyCreateSwitch {
		t.Fatalf("selected action = %q, want %q", selected.Action, ActionDailyCreateSwitch)
	}
	if selected.Value != "feature" {
		t.Fatalf("selected value = %q, want feature", selected.Value)
	}
	if !after.Quitting {
		t.Fatal("prompt submit should quit after running the selected action")
	}
	if cmd == nil {
		t.Fatal("prompt submit should return tea.Quit command")
	}
}

func TestModelDisplaysActionError(t *testing.T) {
	model := NewModel(Options{
		Title: "workon",
		Mode:  ModeSetup,
		Handler: func(ActionRequest) (string, error) {
			return "", errTestAction
		},
	})
	model.Cursor = 1

	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updated, _ = updated.(Model).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("https://example.test/repo.git")})
	updated, cmd = updated.(Model).Update(tea.KeyMsg{Type: tea.KeyEnter})
	after := updated.(Model)

	if after.Quitting {
		t.Fatal("action errors should keep the model open")
	}
	if cmd != nil {
		t.Fatal("action errors should not quit")
	}
	if !strings.Contains(after.View(), "test action failed") {
		t.Fatalf("View() should include action error, got:\n%s", after.View())
	}
}

func TestModelRunsImmediateActionsWithoutPrompt(t *testing.T) {
	var selected ActionRequest
	model := NewModel(Options{
		Title: "workon",
		Mode:  ModeOrganize,
		Handler: func(request ActionRequest) (string, error) {
			selected = request
			return "", nil
		},
	})

	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	after := updated.(Model)

	if selected.Action != ActionOrganizeDryRun {
		t.Fatalf("selected action = %q, want %q", selected.Action, ActionOrganizeDryRun)
	}
	if selected.Value != "" {
		t.Fatalf("selected value = %q, want empty", selected.Value)
	}
	if after.Prompting {
		t.Fatal("organize dry-run should not prompt")
	}
	if !after.Quitting || cmd == nil {
		t.Fatal("successful immediate action should quit")
	}
}

func TestModelKeepsBranchCleanupResultVisible(t *testing.T) {
	model := NewModel(Options{
		Title: "workon",
		Items: []Item{{
			Label:  "List branches with no upstream",
			Action: ActionDailyBranchesNoUpstream,
		}},
		Handler: func(request ActionRequest) (string, error) {
			if request.Action != ActionDailyBranchesNoUpstream {
				t.Fatalf("action = %q, want %q", request.Action, ActionDailyBranchesNoUpstream)
			}
			return "local-clean upstream=none dirty=no", nil
		},
	})

	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	after := updated.(Model)

	if after.Quitting || cmd != nil {
		t.Fatal("branch cleanup result should stay visible instead of quitting")
	}
	if !strings.Contains(after.View(), "local-clean upstream=none dirty=no") {
		t.Fatalf("view should include branch cleanup result:\n%s", after.View())
	}
}
