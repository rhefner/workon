package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type Mode string

const (
	ModeDaily    Mode = "daily"
	ModeSetup    Mode = "setup"
	ModeOrganize Mode = "organize"
	ModeConfig   Mode = "config"
)

type Options struct {
	Title    string
	Mode     Mode
	Items    []Item
	Handler  ActionHandler
	Renderer *lipgloss.Renderer
}

type ActionID string

const (
	ActionDailyCreateSwitch                  ActionID = "daily.create-switch"
	ActionDailyChooseBase                    ActionID = "daily.choose-base"
	ActionDailyBranchPrefix                  ActionID = "daily.branch-prefix"
	ActionDailyMainLayout                    ActionID = "daily.main-layout"
	ActionDailyRemoveCurrent                 ActionID = "daily.remove-current"
	ActionDailySwitchWorktree                ActionID = "daily.switch-worktree"
	ActionDailyRemoveWorktree                ActionID = "daily.remove-worktree"
	ActionDailyBranchesNoUpstream            ActionID = "daily.branches-no-upstream"
	ActionDailyRemoveBranchesNoUpstream      ActionID = "daily.remove-branches-no-upstream"
	ActionDailyForceRemoveBranchesNoUpstream ActionID = "daily.force-remove-branches-no-upstream"
	ActionSetupInit                          ActionID = "setup.init"
	ActionSetupClone                         ActionID = "setup.clone"
	ActionSetupAttach                        ActionID = "setup.attach"
	ActionSetupCreateGitHub                  ActionID = "setup.create-github"
	ActionOrganizeDryRun                     ActionID = "organize.dry-run"
	ActionOrganizeDirtyReview                ActionID = "organize.dirty-review"
	ActionOrganizeForce                      ActionID = "organize.force"
	ActionConfigBranchPrefix                 ActionID = "config.branch-prefix"
	ActionConfigProviderUsers                ActionID = "config.provider-users"
	ActionConfigMainLayout                   ActionID = "config.main-layout"
	ActionConfigDefaultBase                  ActionID = "config.default-base"
)

type ActionRequest struct {
	Action ActionID
	Value  string
}

type ActionHandler func(ActionRequest) (string, error)

type SelectList struct {
	Title        string
	Options      []SelectOption
	Action       ActionID
	Help         string
	Legend       string
	ConfirmLabel string
}

type SelectOption struct {
	Label  string
	Help   string
	Value  string
	Tokens []string
}

type Item struct {
	Label        string
	Action       ActionID
	Value        string
	PromptLabel  string
	Help         string
	Children     []Item
	LoadChildren func() ([]Item, error)
	LoadSelect   func() (SelectList, error)
	Confirm      bool
}

type menuState struct {
	Items  []Item
	Cursor int
}

type Model struct {
	Title        string
	Mode         Mode
	Items        []Item
	Cursor       int
	Quitting     bool
	Error        string
	Result       string
	Handler      ActionHandler
	Prompting    bool
	Confirming   bool
	Selecting    bool
	Filtering    bool
	Pending      Item
	Input        textinput.Model
	Select       SelectList
	Selected     map[string]bool
	SelectCursor int
	Renderer     *lipgloss.Renderer
	Stack        []menuState
}

func NewModel(options Options) Model {
	if options.Title == "" {
		options.Title = "workon"
	}
	if options.Mode == "" {
		options.Mode = ModeDaily
	}
	input := textinput.New()
	input.CharLimit = 256
	input.Width = 48
	items := options.Items
	if items == nil {
		items = itemsForMode(options.Mode)
	}
	return Model{
		Title:    options.Title,
		Mode:     options.Mode,
		Items:    items,
		Handler:  options.Handler,
		Input:    input,
		Renderer: options.Renderer,
	}
}

func (m Model) Init() tea.Cmd {
	return nil
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.Filtering {
		return m.updateFilter(msg)
	}
	if m.Confirming {
		return m.updateConfirm(msg)
	}
	if m.Selecting {
		return m.updateSelect(msg)
	}
	if m.Prompting {
		return m.updatePrompt(msg)
	}

	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			m.Quitting = true
			return m, tea.Quit
		case "esc":
			if len(m.Stack) > 0 {
				previous := m.Stack[len(m.Stack)-1]
				m.Stack = m.Stack[:len(m.Stack)-1]
				m.Items = previous.Items
				m.Cursor = previous.Cursor
				m.Error = ""
				return m, nil
			}
			m.Quitting = true
			return m, tea.Quit
		case "down", "j":
			if m.Cursor < len(m.Items)-1 {
				m.Cursor++
			}
		case "up", "k":
			if m.Cursor > 0 {
				m.Cursor--
			}
		case "enter":
			if len(m.Items) == 0 {
				return m, nil
			}
			item := m.Items[m.Cursor]
			if item.LoadSelect != nil {
				selectList, err := item.LoadSelect()
				if err != nil {
					m.Error = err.Error()
					return m, nil
				}
				if len(selectList.Options) == 0 {
					m.Error = "no prunable branches found"
					return m, nil
				}
				m.Selecting = true
				m.Select = selectList
				m.Selected = map[string]bool{}
				m.SelectCursor = 0
				m.Error = ""
				m.Result = ""
				m.Input.SetValue("")
				m.Input.Blur()
				return m, nil
			}
			if item.LoadChildren != nil {
				children, err := item.LoadChildren()
				if err != nil {
					m.Error = err.Error()
					return m, nil
				}
				if len(children) == 0 {
					m.Error = "no items found"
					return m, nil
				}
				m.Stack = append(m.Stack, menuState{Items: m.Items, Cursor: m.Cursor})
				m.Items = children
				m.Cursor = 0
				m.Error = ""
				m.Result = ""
				return m, nil
			}
			if item.Children != nil {
				m.Stack = append(m.Stack, menuState{Items: m.Items, Cursor: m.Cursor})
				m.Items = item.Children
				m.Cursor = 0
				m.Error = ""
				return m, nil
			}
			if item.PromptLabel != "" {
				m.Prompting = true
				m.Error = ""
				m.Input.Placeholder = item.PromptLabel
				m.Input.SetValue("")
				m.Input.Focus()
				return m, textinput.Blink
			}
			if item.Confirm {
				m.Confirming = true
				m.Pending = item
				m.Error = ""
				return m, nil
			}
			result, err := m.runAction(item.Action, item.Value)
			if err != nil {
				m.Error = err.Error()
				return m, nil
			}
			if actionStaysOpen(item.Action) {
				m.Result = result
				return m, nil
			}
			m.Quitting = true
			return m, tea.Quit
		}
		return m, nil
	default:
		return m, nil
	}
}

func (m Model) updateSelect(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			m.Quitting = true
			return m, tea.Quit
		case "esc", "q":
			m.Selecting = false
			m.Select = SelectList{}
			m.Selected = nil
			m.SelectCursor = 0
			m.Input.SetValue("")
			m.Input.Blur()
			return m, nil
		case "/":
			m.Filtering = true
			m.Input.Focus()
			return m, textinput.Blink
		case "backspace":
			m.Input.SetValue("")
			m.SelectCursor = 0
			return m, nil
		case "down", "j":
			visible := m.filteredSelectOptions()
			if m.SelectCursor < len(visible)-1 {
				m.SelectCursor++
			}
		case "up", "k":
			if m.SelectCursor > 0 {
				m.SelectCursor--
			}
		case " ":
			visible := m.filteredSelectOptions()
			if len(visible) == 0 {
				return m, nil
			}
			value := visible[m.SelectCursor].Value
			if m.Selected[value] {
				delete(m.Selected, value)
			} else {
				m.Selected[value] = true
			}
		case "enter":
			values := selectedValues(m.Select.Options, m.Selected)
			if len(values) == 0 {
				m.Error = "select at least one branch"
				return m, nil
			}
			m.Pending = Item{
				Label:  m.Select.ConfirmLabel,
				Action: m.Select.Action,
				Value:  strings.Join(values, "\n"),
				Help:   fmt.Sprintf("%s\n\n%s", m.Select.ConfirmLabel, strings.Join(values, "\n")),
			}
			m.Confirming = true
			m.Selecting = false
			m.Filtering = false
			m.Error = ""
			return m, nil
		}
	}
	return m, nil
}

func (m Model) updateFilter(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			m.Quitting = true
			return m, tea.Quit
		case "enter", "esc":
			m.Filtering = false
			m.Input.Blur()
			m.SelectCursor = clampCursor(m.SelectCursor, len(m.filteredSelectOptions()))
			return m, nil
		}
	}
	var cmd tea.Cmd
	m.Input, cmd = m.Input.Update(msg)
	m.SelectCursor = clampCursor(m.SelectCursor, len(m.filteredSelectOptions()))
	return m, cmd
}

func (m Model) updateConfirm(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			m.Quitting = true
			return m, tea.Quit
		case "esc", "n":
			m.Confirming = false
			m.Pending = Item{}
			if m.Select.Action != "" {
				m.Selecting = true
			}
			return m, nil
		case "y", "Y":
			result, err := m.runAction(m.Pending.Action, m.Pending.Value)
			if err != nil {
				m.Error = err.Error()
				return m, nil
			}
			if actionStaysOpen(m.Pending.Action) {
				m.Result = result
				m.Confirming = false
				m.Pending = Item{}
				m.Selecting = false
				m.Select = SelectList{}
				m.Selected = nil
				return m, nil
			}
			m.Quitting = true
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m Model) updatePrompt(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			m.Prompting = false
			m.Input.Blur()
			return m, nil
		case "enter":
			value := strings.TrimSpace(m.Input.Value())
			if value == "" {
				m.Error = "value required"
				return m, nil
			}
			result, err := m.runAction(m.Items[m.Cursor].Action, value)
			if err != nil {
				m.Error = err.Error()
				return m, nil
			}
			if actionStaysOpen(m.Items[m.Cursor].Action) {
				m.Result = result
				m.Prompting = false
				m.Input.Blur()
				return m, nil
			}
			m.Quitting = true
			return m, tea.Quit
		}
	}
	var cmd tea.Cmd
	m.Input, cmd = m.Input.Update(msg)
	return m, cmd
}

func (m Model) runAction(action ActionID, value string) (string, error) {
	if m.Handler == nil {
		return "", nil
	}
	return m.Handler(ActionRequest{Action: action, Value: value})
}

func actionStaysOpen(action ActionID) bool {
	switch action {
	case ActionDailyBranchesNoUpstream, ActionDailyRemoveBranchesNoUpstream, ActionDailyForceRemoveBranchesNoUpstream:
		return true
	default:
		return false
	}
}

func (m Model) View() string {
	renderer := m.Renderer
	if renderer == nil {
		renderer = lipgloss.DefaultRenderer()
	}
	titleStyle := renderer.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	selectedStyle := renderer.NewStyle().Foreground(lipgloss.Color("42"))
	mutedStyle := renderer.NewStyle().Foreground(lipgloss.Color("245"))

	if m.Selecting {
		return m.selectView(renderer, titleStyle, selectedStyle, mutedStyle)
	}

	var builder strings.Builder
	builder.WriteString(titleStyle.Render(m.Title))
	builder.WriteString("\n\n")
	for i, item := range m.Items {
		cursor := " "
		lineStyle := renderer.NewStyle()
		if i == m.Cursor {
			cursor = ">"
			lineStyle = selectedStyle
		}
		builder.WriteString(lineStyle.Render(fmt.Sprintf("%s %s", cursor, item.Label)))
		builder.WriteString("\n")
	}
	if len(m.Items) > 0 && m.Cursor < len(m.Items) && m.Items[m.Cursor].Help != "" {
		builder.WriteString("\n")
		builder.WriteString(mutedStyle.Render(m.Items[m.Cursor].Help))
		builder.WriteString("\n")
	}
	if m.Confirming {
		if m.Pending.Help != "" {
			builder.WriteString("\n")
			builder.WriteString(mutedStyle.Render(m.Pending.Help))
			builder.WriteString("\n")
		}
		builder.WriteString("\n")
		builder.WriteString(renderer.NewStyle().Foreground(lipgloss.Color("214")).Render("Press y to confirm. Esc cancels."))
		builder.WriteString("\n")
	}
	if m.Prompting {
		builder.WriteString("\n")
		builder.WriteString(m.Input.View())
		builder.WriteString("\n")
	}
	if m.Error != "" {
		builder.WriteString("\n")
		builder.WriteString(renderer.NewStyle().Foreground(lipgloss.Color("196")).Render(m.Error))
		builder.WriteString("\n")
	}
	if m.Result != "" {
		builder.WriteString("\n")
		builder.WriteString(mutedStyle.Render(m.Result))
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
	builder.WriteString(mutedStyle.Render("Use up/down, enter, or q."))
	builder.WriteString("\n")
	return builder.String()
}

func (m Model) selectView(renderer *lipgloss.Renderer, titleStyle lipgloss.Style, selectedStyle lipgloss.Style, mutedStyle lipgloss.Style) string {
	var builder strings.Builder
	builder.WriteString(titleStyle.Render(m.Title))
	builder.WriteString("\n")
	if m.Select.Title != "" {
		builder.WriteString(mutedStyle.Render(m.Select.Title))
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
	visible := m.filteredSelectOptions()
	for i, option := range visible {
		cursor := " "
		lineStyle := renderer.NewStyle()
		if i == m.SelectCursor {
			cursor = ">"
			lineStyle = selectedStyle
		}
		check := "[ ]"
		if m.Selected[option.Value] {
			check = "[x]"
		}
		builder.WriteString(lineStyle.Render(fmt.Sprintf("%s %s %s", cursor, check, option.Label)))
		builder.WriteString("\n")
	}
	if len(visible) == 0 {
		builder.WriteString(mutedStyle.Render("No matches."))
		builder.WriteString("\n")
	}
	if len(visible) > 0 && m.SelectCursor < len(visible) && visible[m.SelectCursor].Help != "" {
		builder.WriteString("\n")
		builder.WriteString(mutedStyle.Render(visible[m.SelectCursor].Help))
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
	filter := strings.TrimSpace(m.Input.Value())
	if m.Filtering {
		builder.WriteString("Filter: ")
		builder.WriteString(m.Input.View())
		builder.WriteString("\n")
	} else if filter != "" {
		builder.WriteString(mutedStyle.Render("Filter: " + filter + "  (backspace clears)"))
		builder.WriteString("\n")
	}
	if m.Select.Legend != "" {
		builder.WriteString(mutedStyle.Render(m.Select.Legend))
		builder.WriteString("\n")
	}
	if m.Error != "" {
		builder.WriteString("\n")
		builder.WriteString(renderer.NewStyle().Foreground(lipgloss.Color("196")).Render(m.Error))
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
	builder.WriteString(mutedStyle.Render("Use up/down, space select, / filter, enter remove, esc back."))
	builder.WriteString("\n")
	return builder.String()
}

func (m Model) filteredSelectOptions() []SelectOption {
	query := strings.ToLower(strings.TrimSpace(m.Input.Value()))
	if query == "" {
		return m.Select.Options
	}
	terms := strings.Fields(query)
	filtered := make([]SelectOption, 0, len(m.Select.Options))
	for _, option := range m.Select.Options {
		haystack := strings.ToLower(option.Label + " " + option.Help + " " + strings.Join(option.Tokens, " "))
		matches := true
		for _, term := range terms {
			if !strings.Contains(haystack, strings.ToLower(term)) {
				matches = false
				break
			}
		}
		if matches {
			filtered = append(filtered, option)
		}
	}
	return filtered
}

func selectedValues(options []SelectOption, selected map[string]bool) []string {
	values := make([]string, 0, len(selected))
	for _, option := range options {
		if selected[option.Value] {
			values = append(values, option.Value)
		}
	}
	return values
}

func clampCursor(cursor int, count int) int {
	if count <= 0 {
		return 0
	}
	if cursor >= count {
		return count - 1
	}
	if cursor < 0 {
		return 0
	}
	return cursor
}

func itemsForMode(mode Mode) []Item {
	switch mode {
	case ModeSetup:
		return []Item{
			{Label: "Initialize local repo", Action: ActionSetupInit, Help: "Run git init in current directory."},
			{Label: "Clone generic Git remote", Action: ActionSetupClone, PromptLabel: "Remote URL", Help: "Clone remote repository into current directory."},
			{Label: "Attach existing remote", Action: ActionSetupAttach, PromptLabel: "Remote URL", Help: "Run git init here and add the remote as origin."},
			{Label: "Create GitHub repo", Action: ActionSetupCreateGitHub, PromptLabel: "Repository name [private|public]", Help: "Create a GitHub repository with gh, defaulting private visibility."},
		}
	case ModeOrganize:
		return []Item{
			{Label: "Dry-run worktree organization", Action: ActionOrganizeDryRun, Help: "Show proposed worktree moves without changing files."},
			{Label: "Review blocked dirty worktrees", Action: ActionOrganizeDirtyReview, Help: "Show worktrees blocked by dirty, locked, stale, or colliding paths."},
			{Label: "Include dirty worktrees in dry-run", Action: ActionOrganizeForce, Help: "Include dirty worktrees in proposed moves; applying still requires confirmation."},
		}
	case ModeConfig:
		return []Item{
			{Label: "Branch prefix", Action: ActionConfigBranchPrefix, PromptLabel: "Branch prefix", Help: "Save prefix used for new branch names, such as hef/."},
			{Label: "Provider usernames", Action: ActionConfigProviderUsers, PromptLabel: "provider=username", Help: "Save provider username hints, such as github=hef."},
			{Label: "Main worktree layout", Action: ActionConfigMainLayout, PromptLabel: "current or dedicated", Help: "Save whether main checkout stays here or moves to dedicated main path."},
			{Label: "Default base branch", Action: ActionConfigDefaultBase, PromptLabel: "current or main", Help: "Save whether new worktrees branch from current branch or detected default (main)."},
		}
	default:
		return []Item{
			{Label: "Create worktree", Action: ActionDailyCreateSwitch, PromptLabel: "Branch slug", Help: "Create or switch to a sibling worktree for branch slug."},
			{Label: "Create worktree from base branch", Action: ActionDailyChooseBase, PromptLabel: "Branch slug base branch", Help: "Create a sibling worktree from explicit base branch."},
			{Label: "Switch worktree", Help: "Choose existing worktree and change to it."},
			{Label: "Remove worktree", Help: "Choose a non-main worktree to remove."},
		}
	}
}
