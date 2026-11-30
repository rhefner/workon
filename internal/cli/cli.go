package cli

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/rhefner/workon/internal/config"
	workongit "github.com/rhefner/workon/internal/git"
	"github.com/rhefner/workon/internal/plan"
	"github.com/rhefner/workon/internal/protocol"
	"github.com/rhefner/workon/internal/provider"
	"github.com/rhefner/workon/internal/ui"
)

// interactiveSession tracks whether we can actually interact with a terminal.
// Checking stdin alone is unreliable — backgrounded processes inherit the shell's
// TTY fd. Instead, try opening /dev/tty which only succeeds when there is a real,
// controllable controlling terminal for this process.
var interactiveSession bool

func init() {
	interactiveSession = false
	if f, err := os.Open("/dev/tty"); err == nil {
		_ = f.Close()
	} else {
		return
	}
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		interactiveSession = true
	}
}

var commands = map[string]struct{}{
	"setup":                       {},
	"organize":                    {},
	"config":                      {},
	"branches-no-upstream":        {},
	"remove-branches-no-upstream": {},
}

var interactiveActionHandlers = map[ui.ActionID]func() (protocol.Response, error){
	ui.ActionDailyMainLayout:    func() (protocol.Response, error) { return mainLayoutInfo() },
	ui.ActionDailyRemoveCurrent: func() (protocol.Response, error) { return removeCurrentWorktree() },
	ui.ActionDailyBranchesNoUpstream: func() (protocol.Response, error) {
		return runInteractiveBranchesNoUpstream(false, false)
	},
	ui.ActionDailyRemoveBranchesNoUpstream: func() (protocol.Response, error) {
		return runInteractiveBranchesNoUpstream(true, false)
	},
	ui.ActionDailyForceRemoveBranchesNoUpstream: func() (protocol.Response, error) {
		return runInteractiveBranchesNoUpstream(true, true)
	},
	ui.ActionSetupInit:           func() (protocol.Response, error) { return runSetup(setupOptions{initLocal: true}) },
	ui.ActionOrganizeDryRun:      func() (protocol.Response, error) { return organize(false, false, false) },
	ui.ActionOrganizeDirtyReview: func() (protocol.Response, error) { return organize(false, false, false) },
	ui.ActionOrganizeForce:       func() (protocol.Response, error) { return organize(true, false, false) },
	ui.ActionConfigProviderUsers: func() (protocol.Response, error) { return runConfig(configOptions{}) },
	ui.ActionConfigMainLayout:    func() (protocol.Response, error) { return mainLayoutInfo() },
}

var interactivePayloadHandlers = map[ui.ActionID]func(string) (protocol.Response, error){
	ui.ActionDailyCreateSwitch: func(value string) (protocol.Response, error) { return createBranchWorktree(value, "", "switch", false) },
	ui.ActionDailyChooseBase:   createBranchWorktreeWithBase,
	ui.ActionDailySwitchWorktree: func(value string) (protocol.Response, error) {
		return switchWorktree(value)
	},
	ui.ActionDailyRemoveWorktree: func(value string) (protocol.Response, error) {
		return removeWorktree(value)
	},
	ui.ActionDailyBranchesNoUpstream: func(value string) (protocol.Response, error) {
		return runInteractiveNoUpstreamBranchDetails(value)
	},
	ui.ActionDailyRemoveBranchesNoUpstream: func(value string) (protocol.Response, error) {
		return runInteractiveRemoveNoUpstreamBranch(value, true)
	},
	ui.ActionDailyForceRemoveBranchesNoUpstream: func(value string) (protocol.Response, error) {
		return runInteractiveRemoveNoUpstreamBranch(value, true)
	},
	ui.ActionDailyBranchPrefix: func(value string) (protocol.Response, error) { return runConfig(configOptions{branchPrefix: value}) },
	ui.ActionConfigBranchPrefix: func(value string) (protocol.Response, error) {
		return runConfig(configOptions{branchPrefix: value})
	},
	ui.ActionConfigProviderUsers: func(value string) (protocol.Response, error) {
		providerName, username, err := parseProviderUsername(value)
		if err != nil {
			return protocol.Response{}, err
		}
		return runConfig(configOptions{providerName: providerName, providerUsername: username})
	},
	ui.ActionSetupClone:  func(value string) (protocol.Response, error) { return runSetup(setupOptions{cloneURL: value}) },
	ui.ActionSetupAttach: func(value string) (protocol.Response, error) { return runSetup(setupOptions{attachURL: value}) },
	ui.ActionSetupCreateGitHub: func(value string) (protocol.Response, error) {
		name, visibility, err := parseHostedCreate(value)
		if err != nil {
			return protocol.Response{}, err
		}
		return runSetup(setupOptions{createName: name, visibility: visibility})
	},
	ui.ActionConfigMainLayout: func(value string) (protocol.Response, error) {
		return runConfig(configOptions{mainLayout: value})
	},
	ui.ActionConfigDefaultBase: func(value string) (protocol.Response, error) {
		return runConfig(configOptions{defaultBase: value})
	},
}

var runInteractive = func(mode ui.Mode) error {
	_, err := tea.NewProgram(newInteractiveModel(mode, newInteractiveActionHandler(os.Stderr)), tea.WithOutput(os.Stderr), tea.WithAltScreen()).Run()
	return err
}

var runInteractiveJSON = func(mode ui.Mode) (protocol.Response, error) {
	if !interactiveSession {
		return protocol.Response{Version: protocol.Version, Action: protocol.ActionNone}, fmt.Errorf("workon requires an interactive terminal; use -json instead of --json-wrapper")
	}
	response := protocol.Response{Version: protocol.Version, Action: protocol.ActionNone}
	handler := func(request ui.ActionRequest) (string, error) {
		next, err := responseForInteractiveAction(request)
		if err != nil {
			return "", err
		}
		response = next
		return "", nil
	}
	_, err := tea.NewProgram(newInteractiveModel(mode, handler), tea.WithOutput(os.Stderr), tea.WithAltScreen()).Run()
	return response, err
}

func newInteractiveModel(mode ui.Mode, handler ui.ActionHandler) ui.Model {
	return ui.NewModel(ui.Options{
		Title:    "workon",
		Mode:     mode,
		Items:    interactiveItemsForMode(mode),
		Handler:  handler,
		Renderer: lipgloss.NewRenderer(os.Stderr),
	})
}

func interactiveItemsForMode(mode ui.Mode) []ui.Item {
	if mode != ui.ModeDaily {
		return nil
	}
	worktrees, _ := listWorktrees()
	summaries := summarizeWorktrees(worktrees, true)
	return []ui.Item{
		{Label: "Create worktree", Action: ui.ActionDailyCreateSwitch, PromptLabel: "Branch slug", Help: "Create or switch to a sibling worktree for a branch slug."},
		{Label: "Create worktree from base branch", Action: ui.ActionDailyChooseBase, PromptLabel: "Branch slug and base branch", Help: "Create a sibling worktree from an explicit base branch."},
		{Label: "Switch worktree", Help: "Choose an existing worktree and change to it.", Children: pickerItemsForWorktrees(summaries, ui.ActionDailySwitchWorktree, true)},
		{Label: "Remove worktree", Help: "Choose a non-main worktree to remove.", Children: pickerItemsForWorktrees(summaries, ui.ActionDailyRemoveWorktree, false)},
		{Label: "List Prunable", Help: "Choose no-upstream branches to prune. Filter by branch text or stat tokens.", LoadSelect: loadPrunableBranchSelector},
	}
}

func Run(args []string, stdout io.Writer, stderr io.Writer) int {
	flags := flag.NewFlagSet("workon", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprint(flags.Output(), userFacingUsage())
	}
	jsonMode := flags.Bool("json", false, "emit wrapper JSON")
	jsonWrapperMode := flags.Bool("json-wrapper", false, "run interactive UI and emit wrapper JSON")
	branchSlug := flags.String("branch", "", "branch slug to create or switch to")
	baseBranch := flags.String("base", "", "base branch for new worktrees")
	existingMode := flags.String("existing", "switch", "existing branch handling: switch or variant")
	force := flags.Bool("force", false, "include dirty worktrees in organize dry-runs or remove no-upstream branches")
	applyOrganize := flags.Bool("apply", false, "apply organize moves")
	confirm := flags.Bool("confirm", false, "confirm filesystem-changing operations")
	setupInit := flags.Bool("init", false, "initialize the current directory as a git repository")
	setupClone := flags.String("clone", "", "clone a generic git remote into the current directory")
	setupAttach := flags.String("attach", "", "attach the current directory to an existing git remote")
	setupCreate := flags.String("create", "", "create a hosted repository")
	setupVisibility := flags.String("visibility", "private", "hosted repository visibility: private or public")
	configBranchPrefix := flags.String("branch-prefix", "", "branch prefix to save in workon config")
	configDefaultBase := flags.String("default-base", "", "default base for new worktrees: current or main")
	configMainLayout := flags.String("main-layout", "", "main worktree layout to save: current or dedicated")
	commandArgs := args
	commandName := ""
	if len(args) > 0 {
		if _, ok := commands[args[0]]; ok {
			commandName = args[0]
			commandArgs = args[1:]
		}
	}
	if err := flags.Parse(commandArgs); err != nil {
		if err == flag.ErrHelp {
			return protocol.ExitOK
		}
		return protocol.ExitError
	}

	remaining := flags.Args()
	if commandName != "" {
		remaining = append([]string{commandName}, remaining...)
	}
	positionalBranchSlug := ""
	if len(remaining) > 0 {
		if _, ok := commands[remaining[0]]; !ok {
			if len(remaining) == 1 {
				positionalBranchSlug = remaining[0]
				remaining = nil
			} else {
				fmt.Fprintf(stderr, "unexpected arguments: %s\n", strings.Join(remaining, " "))
				return protocol.ExitError
			}
		}
	}
	effectiveBranchSlug := *branchSlug
	if effectiveBranchSlug == "" {
		effectiveBranchSlug = positionalBranchSlug
	}

	if *jsonMode || *jsonWrapperMode {
		response := protocol.Response{Version: protocol.Version, Action: protocol.ActionNone}
		if *jsonWrapperMode && shouldRunInteractiveWrapper(remaining, effectiveBranchSlug, *setupInit, *setupClone, *setupAttach, *setupCreate, *configBranchPrefix, *configDefaultBase, *configMainLayout, *force, *applyOrganize, *confirm) {
			var err error
			response, err = runInteractiveJSON(modeForCommand(remaining))
			if err != nil {
				fmt.Fprintf(stderr, "run interactive UI: %v\n", err)
				return protocol.ExitError
			}
		} else if len(remaining) > 0 && remaining[0] == "config" {
			var err error
			response, err = runConfig(configOptions{
				branchPrefix: *configBranchPrefix,
				defaultBase:  *configDefaultBase,
				mainLayout:   *configMainLayout,
				apply:        *applyOrganize,
				confirm:      *confirm,
			})
			if err != nil {
				fmt.Fprintf(stderr, "config: %v\n", err)
				return protocol.ExitError
			}
		} else if len(remaining) > 0 && remaining[0] == "setup" {
			var err error
			response, err = runSetup(setupOptions{
				initLocal:  *setupInit,
				cloneURL:   *setupClone,
				attachURL:  *setupAttach,
				createName: *setupCreate,
				visibility: *setupVisibility,
			})
			if err != nil {
				fmt.Fprintf(stderr, "setup: %v\n", err)
				return protocol.ExitError
			}
		} else if len(remaining) > 0 && remaining[0] == "organize" {
			var err error
			response, err = organize(*force, *applyOrganize, *confirm)
			if err != nil {
				fmt.Fprintf(stderr, "%v\n", err)
				return protocol.ExitError
			}
		} else if len(remaining) > 0 && remaining[0] == "branches-no-upstream" {
			var err error
			response, err = runBranchesNoUpstream(stdout, stderr, false, *force, true)
			if err != nil {
				fmt.Fprintf(stderr, "%v\n", err)
				return protocol.ExitError
			}
		} else if len(remaining) > 0 && remaining[0] == "remove-branches-no-upstream" {
			var err error
			response, err = runBranchesNoUpstream(stdout, stderr, true, *force, true)
			if err != nil {
				fmt.Fprintf(stderr, "%v\n", err)
				return protocol.ExitError
			}
		} else if effectiveBranchSlug != "" {
			var err error
			response, err = createBranchWorktree(effectiveBranchSlug, *baseBranch, *existingMode, *confirm)
			if err != nil {
				fmt.Fprintf(stderr, "%v\n", err)
				return protocol.ExitError
			}
		}
		if err := protocol.WriteResponse(stdout, response); err != nil {
			fmt.Fprintf(stderr, "write protocol response: %v\n", err)
			return protocol.ExitError
		}
		return protocol.ExitCodeForResponse(response)
	}

	if len(remaining) > 0 && remaining[0] == "branches-no-upstream" {
		if _, err := runBranchesNoUpstream(stdout, stderr, false, *force, false); err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return protocol.ExitError
		}
		return protocol.ExitOK
	}
	if len(remaining) > 0 && remaining[0] == "remove-branches-no-upstream" {
		if _, err := runBranchesNoUpstream(stdout, stderr, true, *force, false); err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return protocol.ExitError
		}
		return protocol.ExitOK
	}

	if effectiveBranchSlug != "" {
		response, err := createBranchWorktree(effectiveBranchSlug, *baseBranch, *existingMode, *confirm)
		if err != nil {
			fmt.Fprintf(stderr, "%v\n", err)
			return protocol.ExitError
		}
		writeInteractiveResponse(stderr, response)
		return protocol.ExitCodeForResponse(response)
	}

	mode := modeForCommand(remaining)
	if err := runInteractive(mode); err != nil {
		fmt.Fprintf(stderr, "run interactive UI: %v\n", err)
		return protocol.ExitError
	}
	return protocol.ExitOK
}

func userFacingUsage() string {
	return `Usage: workon [branch-slug|setup|organize|config|branches-no-upstream|remove-branches-no-upstream] [flags]

Commands:
  workon       Open the context-aware menu
  workon foo   Create or switch to branch worktree foo
  setup        Initialize, clone, attach, or create a repository
  organize     Dry-run or apply worktree organization
  config       Update Workon defaults
  branches-no-upstream        List local branches with no upstream
  remove-branches-no-upstream Remove safe local branches with no upstream

Common flags:
  -branch string          create or switch to a branch worktree
  -base string            base branch for a new worktree
  -existing string        existing branch handling: switch or variant
  -init                   initialize the current directory as a git repository
  -clone string           clone a generic Git remote into the current directory
  -attach string          attach the current directory to an existing Git remote
  -create string          create a hosted repository
  -visibility string      hosted repository visibility: private or public
  -branch-prefix string   branch prefix to save in Workon config
  -default-base string    default base for new worktrees: current or main
  -main-layout string     main worktree layout to save: current or dedicated
  -force                  include dirty worktrees in organize dry-runs or no-upstream branch removal
  -apply                  apply organize moves
  -confirm                confirm filesystem-changing operations
`
}

func shouldRunInteractiveWrapper(remaining []string, branchSlug string, setupInit bool, setupClone string, setupAttach string, setupCreate string, configBranchPrefix string, configDefaultBase string, configMainLayout string, force bool, apply bool, confirm bool) bool {
	if branchSlug != "" || setupInit || setupClone != "" || setupAttach != "" || setupCreate != "" || configBranchPrefix != "" || configDefaultBase != "" || configMainLayout != "" || force || apply || confirm {
		return false
	}
	if len(remaining) == 0 {
		return true
	}
	switch remaining[0] {
	case "setup", "config":
		return true
	default:
		return false
	}
}

type configOptions struct {
	branchPrefix     string
	defaultBase      string
	mainLayout       string
	providerName     string
	providerUsername string
	apply            bool
	confirm          bool
}

func runConfig(options configOptions) (protocol.Response, error) {
	cfg, err := config.Load()
	if err != nil {
		return protocol.Response{}, err
	}
	changed := false
	if options.branchPrefix != "" {
		cfg.BranchPrefix = options.branchPrefix
		changed = true
	}
	if options.defaultBase != "" {
		if options.defaultBase != string(config.DefaultBaseCurrent) && options.defaultBase != string(config.DefaultBaseMain) {
			return protocol.Response{}, fmt.Errorf("default base must be %q or %q", config.DefaultBaseCurrent, config.DefaultBaseMain)
		}
		cfg.DefaultBase = config.DefaultBaseChoice(options.defaultBase)
		changed = true
	}
	if options.mainLayout != "" {
		if options.mainLayout != string(config.MainLayoutCurrent) && options.mainLayout != string(config.MainLayoutDedicated) {
			return protocol.Response{}, fmt.Errorf("main layout must be %q or %q", config.MainLayoutCurrent, config.MainLayoutDedicated)
		}
		repoKey, err := gitOutput("rev-parse", "--show-toplevel")
		if err != nil {
			return protocol.Response{}, fmt.Errorf("main layout requires a git repository")
		}
		cfg.MainLayouts[strings.TrimSpace(repoKey)] = config.MainLayoutChoice(options.mainLayout)
		changed = true
	}
	if options.providerName != "" {
		cfg.ProviderUsernames[options.providerName] = options.providerUsername
		changed = true
	}
	if changed {
		if err := config.Save(cfg); err != nil {
			return protocol.Response{}, err
		}
		if options.mainLayout == string(config.MainLayoutDedicated) && options.apply {
			if !options.confirm {
				return protocol.Response{}, fmt.Errorf("main layout apply requires explicit confirmation")
			}
			return applyDedicatedMainLayout()
		}
		return protocol.Response{Version: protocol.Version, Action: protocol.ActionNone, Message: "updated config"}, nil
	}
	return protocol.Response{Version: protocol.Version, Action: protocol.ActionNone, Message: "config unchanged", Data: cfg}, nil
}

func applyDedicatedMainLayout() (protocol.Response, error) {
	current, err := gitOutput("rev-parse", "--show-toplevel")
	if err != nil {
		return protocol.Response{}, fmt.Errorf("main layout requires a git repository")
	}
	current = strings.TrimSpace(current)
	decision := plan.PlanMainLayout(current, plan.MainLayoutDedicated)
	if filepath.Clean(current) == filepath.Clean(decision.MainPath) {
		return protocol.Response{Version: protocol.Version, Action: protocol.ActionCD, CWD: decision.MainPath, Message: "main layout already dedicated"}, nil
	}
	if _, err := os.Stat(decision.MainPath); err == nil {
		return protocol.Response{}, fmt.Errorf("dedicated main path already exists: %s", decision.MainPath)
	}
	if err := os.Rename(current, decision.MainPath); err != nil {
		return protocol.Response{}, fmt.Errorf("move main checkout to %s: %w", decision.MainPath, err)
	}
	return protocol.Response{
		Version: protocol.Version,
		Action:  protocol.ActionCD,
		CWD:     decision.MainPath,
		Message: "moved main checkout",
	}, nil
}

func createBranchWorktreeWithBase(value string) (protocol.Response, error) {
	slug, base, err := parseBranchBase(value)
	if err != nil {
		return protocol.Response{}, err
	}
	return createBranchWorktree(slug, base, "switch", true)
}

func parseBranchBase(value string) (string, string, error) {
	parts := strings.Fields(value)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("enter branch slug and base branch separated by a space")
	}
	return parts[0], parts[1], nil
}

func parseProviderUsername(value string) (string, string, error) {
	providerName, username, ok := strings.Cut(strings.TrimSpace(value), "=")
	if !ok || strings.TrimSpace(providerName) == "" || strings.TrimSpace(username) == "" {
		return "", "", fmt.Errorf("enter provider=username")
	}
	return strings.TrimSpace(providerName), strings.TrimSpace(username), nil
}

func parseHostedCreate(value string) (string, string, error) {
	parts := strings.Fields(value)
	if len(parts) == 0 {
		return "", "", fmt.Errorf("enter repository name")
	}
	visibility := string(provider.VisibilityPrivate)
	if len(parts) > 1 {
		visibility = parts[1]
	}
	if visibility != string(provider.VisibilityPrivate) && visibility != string(provider.VisibilityPublic) {
		return "", "", fmt.Errorf("visibility must be %q or %q", provider.VisibilityPrivate, provider.VisibilityPublic)
	}
	return parts[0], visibility, nil
}

func mainLayoutInfo() (protocol.Response, error) {
	current, err := gitOutput("rev-parse", "--show-toplevel")
	if err != nil {
		return protocol.Response{}, fmt.Errorf("not in a git repository")
	}
	current = strings.TrimSpace(current)
	return protocol.Response{
		Version: protocol.Version,
		Action:  protocol.ActionNone,
		Message: "main layout choices",
		Data: map[string]plan.MainLayoutDecision{
			string(plan.MainLayoutCurrent):   plan.PlanMainLayout(current, plan.MainLayoutCurrent),
			string(plan.MainLayoutDedicated): plan.PlanMainLayout(current, plan.MainLayoutDedicated),
		},
	}, nil
}

func newInteractiveActionHandler(output io.Writer) ui.ActionHandler {
	return func(request ui.ActionRequest) (string, error) {
		response, err := responseForInteractiveAction(request)
		if err != nil {
			return "", err
		}
		return writeInteractiveResponse(output, response), nil
	}
}

func responseForInteractiveAction(request ui.ActionRequest) (protocol.Response, error) {
	if response, handled, err := runInteractivePayloadAction(request); handled {
		return response, err
	}

	handler, ok := interactiveActionHandlers[request.Action]
	if !ok {
		return protocol.Response{}, fmt.Errorf("action %s is not implemented yet", request.Action)
	}
	return handler()
}

func runInteractiveBranchesNoUpstream(remove bool, force bool) (protocol.Response, error) {
	var output bytes.Buffer
	response, err := runBranchesNoUpstream(&output, &output, remove, force, false)
	if err != nil {
		return response, err
	}
	if text := strings.TrimRight(output.String(), "\n"); text != "" {
		response.Message = text
	}
	return response, nil
}

func loadPrunableBranchSelector() (ui.SelectList, error) {
	branches, err := branchesNoUpstream(os.Stderr)
	if err != nil {
		return ui.SelectList{}, err
	}
	return ui.SelectList{
		Title:        "Prunable branches",
		Options:      selectOptionsForPrunableBranches(branches),
		Action:       ui.ActionDailyRemoveBranchesNoUpstream,
		Legend:       "Legend: ✎ dirty, ⌂ worktree, ↑ commits missing from origin, # PR, × gone upstream. Filter examples: dirty, clean, worktree, no-worktree, missing, pr, merged, gone, missing:3",
		ConfirmLabel: "Remove selected branches?",
	}, nil
}

func selectOptionsForPrunableBranches(branches []noUpstreamBranch) []ui.SelectOption {
	options := make([]ui.SelectOption, 0, len(branches))
	for _, branch := range branches {
		options = append(options, ui.SelectOption{
			Label:  formatPrunableBranchOption(branch),
			Help:   formatPrunableBranchHelp(branch),
			Value:  branch.Name,
			Tokens: prunableBranchTokens(branch),
		})
	}
	return options
}

func formatPrunableBranchOption(branch noUpstreamBranch) string {
	parts := []string{branch.Name}
	if branch.UpstreamState == "gone" {
		parts = append(parts, "×")
	}
	if branch.Dirty {
		parts = append(parts, "✎")
	}
	if branch.WorktreePath != "" {
		parts = append(parts, "⌂")
	}
	if branch.MissingOrigin > 0 {
		parts = append(parts, fmt.Sprintf("↑%d", branch.MissingOrigin))
	}
	if branch.PR.Number > 0 {
		parts = append(parts, fmt.Sprintf("#%d", branch.PR.Number), branch.PR.State)
	}
	return strings.Join(parts, " ")
}

func formatPrunableBranchHelp(branch noUpstreamBranch) string {
	fields := []string{branch.Name}
	if branch.UpstreamState == "gone" && branch.Upstream != "" {
		fields = append(fields, "gone upstream "+branch.Upstream)
	}
	if branch.Dirty {
		fields = append(fields, "dirty worktree")
	} else {
		fields = append(fields, "clean")
	}
	if branch.WorktreePath != "" {
		fields = append(fields, "checked out at "+branch.WorktreePath)
	} else {
		fields = append(fields, "not checked out")
	}
	fields = append(fields, fmt.Sprintf("%d commits missing from origin", branch.MissingOrigin))
	if branch.PR.Number > 0 {
		fields = append(fields, fmt.Sprintf("PR #%d %s", branch.PR.Number, branch.PR.State))
	} else {
		fields = append(fields, "no PR")
	}
	return strings.Join(fields, " · ")
}

func prunableBranchTokens(branch noUpstreamBranch) []string {
	tokens := []string{
		branch.Name,
		"missing:" + fmt.Sprint(branch.MissingOrigin),
	}
	if branch.UpstreamState != "" {
		tokens = append(tokens, branch.UpstreamState, "upstream-"+branch.UpstreamState)
	}
	if branch.Upstream != "" {
		tokens = append(tokens, branch.Upstream)
	}
	if branch.Dirty {
		tokens = append(tokens, "dirty")
	} else {
		tokens = append(tokens, "clean")
	}
	if branch.WorktreePath != "" {
		tokens = append(tokens, "worktree", branch.WorktreePath)
	} else {
		tokens = append(tokens, "no-worktree")
	}
	if branch.MissingOrigin > 0 {
		tokens = append(tokens, "missing")
	} else {
		tokens = append(tokens, "no-missing")
	}
	if branch.PR.Number > 0 {
		tokens = append(tokens, "pr", "pr:"+fmt.Sprint(branch.PR.Number), branch.PR.State)
	} else {
		tokens = append(tokens, "no-pr")
	}
	return tokens
}

func runInteractiveNoUpstreamBranchDetails(branchName string) (protocol.Response, error) {
	branch, err := findNoUpstreamBranch(branchName)
	if err != nil {
		return protocol.Response{}, err
	}
	return protocol.Response{
		Version: protocol.Version,
		Action:  protocol.ActionNone,
		Message: formatNoUpstreamBranch(branch),
		Data:    branch,
	}, nil
}

func runInteractiveRemoveNoUpstreamBranch(value string, force bool) (protocol.Response, error) {
	branchNames := selectedBranchNames(value)
	if len(branchNames) == 0 {
		return protocol.Response{}, fmt.Errorf("no branches selected")
	}
	branches, err := findNoUpstreamBranches(branchNames)
	if err != nil {
		return protocol.Response{}, err
	}
	results, err := removeNoUpstreamBranches(branches, force)
	if err != nil {
		return protocol.Response{}, err
	}
	var output bytes.Buffer
	printBranchRemoval(&output, results)
	return protocol.Response{
		Version: protocol.Version,
		Action:  protocol.ActionNone,
		Message: strings.TrimRight(output.String(), "\n"),
		Data:    results,
	}, nil
}

func selectedBranchNames(value string) []string {
	var names []string
	for _, line := range strings.Split(value, "\n") {
		name := strings.TrimSpace(line)
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}

func findNoUpstreamBranch(branchName string) (noUpstreamBranch, error) {
	branches, err := findNoUpstreamBranches([]string{branchName})
	if err != nil {
		return noUpstreamBranch{}, err
	}
	return branches[0], nil
}

func findNoUpstreamBranches(branchNames []string) ([]noUpstreamBranch, error) {
	branches, err := branchesNoUpstream(os.Stderr)
	if err != nil {
		return nil, err
	}
	remaining := make(map[string]struct{}, len(branchNames))
	for _, branchName := range branchNames {
		remaining[branchName] = struct{}{}
	}
	selected := make([]noUpstreamBranch, 0, len(branchNames))
	for _, branch := range branches {
		if _, ok := remaining[branch.Name]; ok {
			selected = append(selected, branch)
			delete(remaining, branch.Name)
		}
	}
	if len(remaining) > 0 {
		for branchName := range remaining {
			return nil, fmt.Errorf("branch %q is no longer a no-upstream branch", branchName)
		}
	}
	return selected, nil
}

func runInteractivePayloadAction(request ui.ActionRequest) (protocol.Response, bool, error) {
	handler, ok := interactivePayloadHandlers[request.Action]
	if !ok {
		return protocol.Response{}, false, nil
	}
	response, err := handler(request.Value)
	return response, true, err
}

func writeInteractiveResponse(output io.Writer, response protocol.Response) string {
	if response.CWD != "" {
		message := response.Message
		if message == "" {
			message = "selected worktree"
		}
		result := fmt.Sprintf("%s at %s\nIf your shell stayed put, reload your shell or run: cd %s", message, response.CWD, response.CWD)
		fmt.Fprintln(output, result)
		return result
	}
	if response.Message != "" {
		fmt.Fprintln(output, response.Message)
		return response.Message
	}
	return ""
}

func modeForCommand(remaining []string) ui.Mode {
	if len(remaining) == 0 {
		if !isGitRepository() {
			return ui.ModeSetup
		}
		return ui.ModeDaily
	}
	switch remaining[0] {
	case "setup":
		return ui.ModeSetup
	case "organize":
		return ui.ModeOrganize
	case "config":
		return ui.ModeConfig
	default:
		return ui.ModeDaily
	}
}

func isGitRepository() bool {
	return gitRun("rev-parse", "--is-inside-work-tree") == nil
}

type setupOptions struct {
	initLocal  bool
	cloneURL   string
	attachURL  string
	createName string
	visibility string
}

func runSetup(options setupOptions) (protocol.Response, error) {
	response := protocol.Response{Version: protocol.Version, Action: protocol.ActionNone}
	switch {
	case options.initLocal:
		if err := gitRun("init"); err != nil {
			return protocol.Response{}, err
		}
		response.Message = "initialized repository"
	case options.cloneURL != "":
		if err := gitRun("clone", options.cloneURL, "."); err != nil {
			return protocol.Response{}, err
		}
		response.Message = "cloned repository"
	case options.attachURL != "":
		if err := gitRun("init"); err != nil {
			return protocol.Response{}, err
		}
		if err := gitRun("remote", "add", "origin", options.attachURL); err != nil {
			return protocol.Response{}, err
		}
		response.Message = "attached remote"
	case options.createName != "":
		visibility := provider.VisibilityPrivate
		if options.visibility == string(provider.VisibilityPublic) {
			visibility = provider.VisibilityPublic
		}
		command, err := provider.GitHub{}.CreateRepoCommand(provider.CreateRepoRequest{
			Name:       options.createName,
			Visibility: visibility,
		})
		if err != nil {
			return protocol.Response{}, err
		}
		if err := runCommand(command...); err != nil {
			return protocol.Response{}, err
		}
		response.Message = "created hosted repository"
	}
	return response, nil
}

func organize(force bool, apply bool, confirm bool) (protocol.Response, error) {
	output, err := gitOutput("worktree", "list", "--porcelain")
	if err != nil {
		return protocol.Response{}, fmt.Errorf("list worktrees: %w", err)
	}
	worktrees, err := workongit.ParseWorktreeListPorcelain(output)
	if err != nil {
		return protocol.Response{}, fmt.Errorf("parse worktrees: %w", err)
	}
	if len(worktrees) == 0 {
		return protocol.Response{Version: protocol.Version, Action: protocol.ActionNone}, nil
	}

	root := filepath.Dir(worktrees[0].Path)
	statuses := make([]plan.WorktreeStatus, 0, len(worktrees))
	for index, worktree := range worktrees {
		if index == 0 {
			continue
		}
		if worktree.Branch == "" {
			continue
		}
		statuses = append(statuses, plan.WorktreeStatus{
			Path:           worktree.Path,
			Branch:         worktree.Branch,
			Dirty:          worktreeDirty(worktree.Path),
			Locked:         worktree.Locked,
			Detached:       worktree.Detached,
			Prunable:       worktree.Prunable,
			PrunableReason: worktree.PrunableReason,
		})
	}

	organizePlan := plan.PlanOrganize(root, statuses, plan.OrganizeOptions{
		Force:         force,
		ExistingPaths: existingPathsFor(statuses, root),
	})
	if apply {
		if !confirm {
			return protocol.Response{}, fmt.Errorf("organize apply requires explicit confirmation")
		}
		if err := applyOrganizePlan(organizePlan, force); err != nil {
			return protocol.Response{}, err
		}
	}
	return protocol.Response{
		Version: protocol.Version,
		Action:  protocol.ActionNone,
		Message: organizeMessage(apply),
		Data:    organizePlan,
	}, nil
}

func organizeMessage(apply bool) string {
	if apply {
		return "organize applied"
	}
	return "organize dry-run"
}

func listWorktrees() ([]workongit.Worktree, error) {
	output, err := gitOutput("worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("list worktrees: %w", err)
	}
	worktrees, err := workongit.ParseWorktreeListPorcelain(output)
	if err != nil {
		return nil, fmt.Errorf("parse worktrees: %w", err)
	}
	return worktrees, nil
}

type worktreeSummary struct {
	Path          string
	Branch        string
	Ahead         int
	Behind        int
	Dirty         bool
	Current       bool
	DiffError     string
	BaseBranch    string
	BaseAhead     int
	BaseBehind    int
	BaseDiffError string
}

type worktreePickerRequest struct {
	Worktree worktreeSummary
	Action   ui.ActionID
	Index    int
}

func summarizeWorktrees(worktrees []workongit.Worktree, fastMode bool) []worktreeSummary {
	summaries := make([]worktreeSummary, 0, len(worktrees))
	currentPath := strings.TrimSpace(gitOutputOrEmpty("rev-parse", "--show-toplevel"))
	mainHead := ""
	mainBranch := ""
	if len(worktrees) > 0 {
		mainHead = strings.TrimSpace(gitOutputOrEmpty("-C", worktrees[0].Path, "rev-parse", "HEAD"))
		mainBranch = worktrees[0].Branch
	}
	branchNames := cachedBranchNames()
	for index, worktree := range worktrees {
		summary := worktreeSummary{
			Path:    worktree.Path,
			Branch:  worktree.Branch,
			Dirty:   worktreeDirty(worktree.Path),
			Current: currentPath != "" && sameFilesystemPath(currentPath, worktree.Path),
		}
		worktreeHead := strings.TrimSpace(gitOutputOrEmpty("-C", worktree.Path, "rev-parse", "HEAD"))
		if mainHead != "" && worktreeHead != "" {
			counts, err := gitOutput("-C", worktree.Path, "rev-list", "--left-right", "--count", mainHead+"..."+worktreeHead)
			if err != nil {
				summary.DiffError = "comparison unavailable"
			} else {
				fields := strings.Fields(counts)
				if len(fields) == 2 {
					fmt.Sscanf(fields[0], "%d", &summary.Behind)
					fmt.Sscanf(fields[1], "%d", &summary.Ahead)
				}
			}
		}
		if !fastMode && index > 0 && summary.Branch != "" && worktreeHead != "" {
			base := detectBaseBranch(worktree.Path, summary.Branch, mainBranch, branchNames)
			if base != "" {
				summary.BaseBranch = base
				baseHead := strings.TrimSpace(gitOutputOrEmpty("-C", worktree.Path, "rev-parse", base))
				if baseHead != "" {
					counts, err := gitOutput("-C", worktree.Path, "rev-list", "--left-right", "--count", baseHead+"..."+worktreeHead)
					if err != nil {
						summary.BaseDiffError = "comparison unavailable"
					} else {
						fields := strings.Fields(counts)
						if len(fields) == 2 {
							fmt.Sscanf(fields[0], "%d", &summary.BaseBehind)
							fmt.Sscanf(fields[1], "%d", &summary.BaseAhead)
						}
					}
				}
			}
		}
		summaries = append(summaries, summary)
	}
	return summaries
}

func pickerItemsForWorktrees(worktrees []worktreeSummary, action ui.ActionID, includeMain bool) []ui.Item {
	items := make([]ui.Item, 0, len(worktrees))
	for index, worktree := range worktrees {
		if index == 0 && !includeMain {
			continue
		}
		items = append(items, pickerItemForWorktree(worktreePickerRequest{Worktree: worktree, Action: action, Index: index}))
	}
	return items
}

func pickerItemForWorktree(request worktreePickerRequest) ui.Item {
	return ui.Item{
		Label:   worktreePickerLabel(request.Worktree, request.Index),
		Action:  request.Action,
		Value:   request.Worktree.Path,
		Help:    worktreePickerHelp(request),
		Confirm: request.Action == ui.ActionDailyRemoveWorktree,
	}
}

func worktreePickerLabel(worktree worktreeSummary, index int) string {
	name := worktree.Branch
	if name == "" {
		name = filepath.Base(worktree.Path)
	}
	if index == 0 && name == "" {
		name = "main"
	}
	if worktree.Current {
		name = "* " + name
	}
	return fmt.Sprintf("%s  %s", name, worktree.Path)
}

func worktreePickerHelp(request worktreePickerRequest) string {
	switch request.Action {
	case ui.ActionDailySwitchWorktree:
		help := fmt.Sprintf("Change your shell to %s.", request.Worktree.Path)
		if request.Worktree.Current {
			help += " This is the current worktree."
		}
		return help
	case ui.ActionDailyRemoveWorktree:
		if request.Index == 0 {
			return "The main worktree cannot be removed."
		}
		return removeWorktreeSummary(request.Worktree)
	default:
		return ""
	}
}

func removeWorktreeSummary(worktree worktreeSummary) string {
	branch := worktree.Branch
	if branch == "" {
		branch = "detached"
	}
	dirty := "clean"
	if worktree.Dirty {
		dirty = "dirty"
	}
	lines := []string{
		fmt.Sprintf("Remove %s", worktree.Path),
		fmt.Sprintf("Branch: %s", branch),
	}
	if worktree.BaseBranch != "" {
		baseComparison := fmt.Sprintf("%d ahead, %d behind", worktree.BaseAhead, worktree.BaseBehind)
		if worktree.BaseDiffError != "" {
			baseComparison = worktree.BaseDiffError
		}
		lines = append(lines, fmt.Sprintf("Compared to %s: %s", worktree.BaseBranch, baseComparison))
	}
	comparison := fmt.Sprintf("%d ahead, %d behind", worktree.Ahead, worktree.Behind)
	if worktree.DiffError != "" {
		comparison = worktree.DiffError
	}
	lines = append(lines, fmt.Sprintf("Compared with main: %s", comparison))
	lines = append(lines, fmt.Sprintf("Status: %s", dirty))
	return strings.Join(lines, "\n")
}

func existingPathsFor(statuses []plan.WorktreeStatus, root string) map[string]bool {
	paths := map[string]bool{}
	for _, status := range statuses {
		paths[filepath.Clean(status.Path)] = true
	}
	for _, status := range statuses {
		destination := plan.WorktreePath(root, status.Branch)
		if _, err := os.Stat(destination); err == nil {
			paths[filepath.Clean(destination)] = true
		}
	}
	return paths
}

func applyOrganizePlan(organizePlan plan.OrganizePlan, force bool) error {
	for _, item := range organizePlan.Items {
		if item.Action != plan.OrganizeMove {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(item.Destination), 0o755); err != nil {
			return fmt.Errorf("create destination parent for %s: %w", item.Destination, err)
		}
		args := []string{"worktree", "move"}
		if force || item.RequiresConfirmation {
			args = append(args, "-f")
		}
		args = append(args, item.Source, item.Destination)
		if err := gitRun(args...); err != nil {
			return fmt.Errorf("move %s to %s: %w", item.Source, item.Destination, err)
		}
	}
	return nil
}

func removeCurrentWorktree() (protocol.Response, error) {
	current, err := gitOutput("rev-parse", "--show-toplevel")
	if err != nil {
		return protocol.Response{}, fmt.Errorf("not in a git repository")
	}
	return removeWorktree(strings.TrimSpace(current))
}

func switchWorktree(path string) (protocol.Response, error) {
	target := strings.TrimSpace(path)
	if target == "" {
		return protocol.Response{}, fmt.Errorf("choose a worktree")
	}
	worktrees, err := listWorktrees()
	if err != nil {
		return protocol.Response{}, err
	}
	for _, worktree := range worktrees {
		if sameFilesystemPath(target, worktree.Path) {
			return protocol.Response{
				Version: protocol.Version,
				Action:  protocol.ActionCD,
				CWD:     worktree.Path,
				Message: "switched worktree",
			}, nil
		}
	}
	return protocol.Response{}, fmt.Errorf("worktree not found: %s", target)
}

func removeWorktree(path string) (protocol.Response, error) {
	target := strings.TrimSpace(path)
	if target == "" {
		return protocol.Response{}, fmt.Errorf("choose a worktree")
	}
	current, err := gitOutput("rev-parse", "--show-toplevel")
	if err != nil {
		return protocol.Response{}, fmt.Errorf("not in a git repository")
	}
	current = strings.TrimSpace(current)

	worktrees, err := listWorktrees()
	if err != nil {
		return protocol.Response{}, err
	}
	if len(worktrees) == 0 {
		return protocol.Response{}, fmt.Errorf("no worktrees found")
	}

	mainPath := worktrees[0].Path
	if sameFilesystemPath(target, mainPath) {
		return protocol.Response{}, fmt.Errorf("refusing to remove the main worktree")
	}

	var targetWorktree string
	for _, worktree := range worktrees[1:] {
		if sameFilesystemPath(target, worktree.Path) {
			targetWorktree = worktree.Path
			break
		}
	}
	if targetWorktree == "" {
		return protocol.Response{}, fmt.Errorf("worktree not found: %s", target)
	}

	removingCurrent := sameFilesystemPath(current, targetWorktree)
	if removingCurrent {
		if err := os.Chdir(mainPath); err != nil {
			return protocol.Response{}, fmt.Errorf("change to main worktree %s: %w", mainPath, err)
		}
	}
	if err := gitRun("worktree", "remove", targetWorktree); err != nil {
		return protocol.Response{}, fmt.Errorf("remove worktree %s: %w", targetWorktree, err)
	}

	if !removingCurrent {
		return protocol.Response{
			Version: protocol.Version,
			Action:  protocol.ActionNone,
			Message: "removed worktree",
		}, nil
	}

	return protocol.Response{
		Version: protocol.Version,
		Action:  protocol.ActionCD,
		CWD:     mainPath,
		Message: "removed worktree",
	}, nil
}

func sameFilesystemPath(left string, right string) bool {
	leftResolved, leftErr := filepath.EvalSymlinks(left)
	rightResolved, rightErr := filepath.EvalSymlinks(right)
	if leftErr == nil {
		left = leftResolved
	}
	if rightErr == nil {
		right = rightResolved
	}
	return filepath.Clean(left) == filepath.Clean(right)
}

type worktreeRootCandidate struct {
	path  string
	count int
}

func inferManagedWorktreeRoot(currentRepoRoot string, worktrees []workongit.Worktree) string {
	fallback := filepath.Dir(filepath.Clean(currentRepoRoot))
	candidates := map[string]worktreeRootCandidate{}
	for _, worktree := range worktrees {
		root, ok := mirroredBranchRoot(worktree.Path, worktree.Branch)
		if !ok {
			continue
		}
		if sameFilesystemPath(worktree.Path, currentRepoRoot) {
			return root
		}
		entry := candidates[root]
		entry.path = root
		entry.count++
		candidates[root] = entry
	}
	var best worktreeRootCandidate
	for _, entry := range candidates {
		if best.path == "" || betterWorktreeRootCandidate(entry, best, currentRepoRoot) {
			best = entry
		}
	}
	if best.path != "" {
		return best.path
	}
	return fallback
}

func mirroredBranchRoot(worktreePath string, branch string) (string, bool) {
	branchPath := filepath.FromSlash(strings.Trim(branch, "/"))
	if branchPath == "" || branchPath == "." {
		return "", false
	}
	cleanPath := filepath.Clean(worktreePath)
	suffix := string(filepath.Separator) + branchPath
	if !strings.HasSuffix(cleanPath, suffix) {
		return "", false
	}
	root := strings.TrimSuffix(cleanPath, suffix)
	if root == "" {
		return "", false
	}
	return root, true
}

func betterWorktreeRootCandidate(candidate worktreeRootCandidate, current worktreeRootCandidate, currentRepoRoot string) bool {
	candidateContainsCurrent := pathContains(candidate.path, currentRepoRoot)
	currentContainsCurrent := pathContains(current.path, currentRepoRoot)
	if candidateContainsCurrent != currentContainsCurrent {
		return candidateContainsCurrent
	}
	if candidate.count != current.count {
		return candidate.count > current.count
	}
	candidateDepth := pathDepth(candidate.path)
	currentDepth := pathDepth(current.path)
	if candidateDepth != currentDepth {
		return candidateDepth < currentDepth
	}
	return candidate.path < current.path
}

func pathContains(root string, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func pathDepth(path string) int {
	cleaned := filepath.Clean(path)
	if cleaned == string(filepath.Separator) {
		return 0
	}
	return len(strings.Split(strings.Trim(cleaned, string(filepath.Separator)), string(filepath.Separator)))
}

func createBranchWorktree(slug string, base string, existingMode string, confirmDefault bool) (protocol.Response, error) {
	cfg, err := config.Load()
	if err != nil {
		return protocol.Response{}, fmt.Errorf("load config: %w", err)
	}

	repoRoot, err := gitOutput("rev-parse", "--show-toplevel")
	if err != nil {
		return protocol.Response{}, fmt.Errorf("not in a git repository")
	}
	repoRoot = strings.TrimSpace(repoRoot)
	worktrees, err := listWorktrees()
	if err != nil {
		return protocol.Response{}, err
	}
	worktreeRoot := inferManagedWorktreeRoot(repoRoot, worktrees)
	branch := plan.BranchName(cfg.BranchPrefix, slug)
	if existingMode == "variant" && branchExists(branch) {
		branch = plan.ExistingBranchVariant(branch, time.Now())
	}
	destination := plan.WorktreePath(worktreeRoot, branch)

	if existingMode == "switch" {
		if existing, ok := existingWorktreeForBranch(branch); ok {
			return protocol.Response{
				Version: protocol.Version,
				Action:  protocol.ActionCD,
				CWD:     existing,
				Message: "existing worktree",
			}, nil
		}
		if branchExists(branch) {
			if base != "" {
				return protocol.Response{}, fmt.Errorf("branch %q already exists, so --base %q cannot be applied; delete the branch first (git branch -D %s) or use --existing=variant", branch, base, branch)
			}
			if err := gitRun("worktree", "add", destination, branch); err != nil {
				return protocol.Response{}, fmt.Errorf("create worktree for existing branch: %w", err)
			}
			return protocol.Response{
				Version: protocol.Version,
				Action:  protocol.ActionCD,
				CWD:     destination,
				Message: "created worktree for existing branch",
			}, nil
		}
	}

	args := []string{"worktree", "add", "-b", branch, destination}
	if base == "" {
		switch cfg.DefaultBase {
		case config.DefaultBaseMain:
			detected := detectDefaultBase()
			if detected.RequiresConfirmation && !confirmDefault {
				return protocol.Response{}, fmt.Errorf("confirm default branch %q with --confirm or pass --base", detected.Branch)
			}
			base = detected.Branch
		case config.DefaultBaseCurrent, "":
			// Omit the start-point: git worktree add -b <branch> <dest> branches from
			// the current worktree's HEAD (the branch the user is currently on).
			base = ""
		default:
			base = ""
		}
	}
	if base != "" {
		args = append(args, base)
	}
	if err := gitRun(args...); err != nil {
		return protocol.Response{}, fmt.Errorf("create worktree: %w", err)
	}

	return protocol.Response{
		Version: protocol.Version,
		Action:  protocol.ActionCD,
		CWD:     destination,
		Message: "created worktree",
	}, nil
}

func branchExists(branch string) bool {
	return gitRun("show-ref", "--verify", "--quiet", "refs/heads/"+branch) == nil
}

func existingWorktreeForBranch(branch string) (string, bool) {
	output, err := gitOutput("worktree", "list", "--porcelain")
	if err != nil {
		return "", false
	}
	for _, block := range strings.Split(output, "\n\n") {
		lines := strings.Split(block, "\n")
		var path string
		var foundBranch bool
		for _, line := range lines {
			if value, ok := strings.CutPrefix(line, "worktree "); ok {
				path = value
			}
			if value, ok := strings.CutPrefix(line, "branch refs/heads/"); ok && value == branch {
				foundBranch = true
			}
		}
		if path != "" && foundBranch {
			return path, true
		}
	}
	return "", false
}

func detectDefaultBase() workongit.DefaultBranch {
	_ = gitRun("fetch", "--all", "--prune")
	refsOutput, err := gitOutput("for-each-ref", "--format=%(refname)", "refs/remotes/origin", "refs/heads")
	if err != nil {
		return workongit.DefaultBranch{}
	}
	refs := strings.Fields(refsOutput)
	remoteHead, _ := gitOutput("symbolic-ref", "--quiet", "refs/remotes/origin/HEAD")
	return workongit.DetectDefaultBranch(refs, strings.TrimSpace(remoteHead), "")
}

// detectBaseBranch returns the local branch the given worktree branch was most
// likely created from: the closest ancestor branch (excluding itself and the
// default branch), i.e. the one whose tip is reachable from the worktree branch
// with the fewest commits in between. Returns "" when no such branch exists
// (for example when the branch was created directly from main).
func detectBaseBranch(worktreePath string, branch string, defaultBranch string, branchNames []string) string {
	if branch == "" || len(branchNames) == 0 {
		return ""
	}
	best := ""
	bestDistance := -1
	for _, candidate := range branchNames {
		if candidate == branch || candidate == defaultBranch {
			continue
		}
		if gitRun("-C", worktreePath, "merge-base", "--is-ancestor", candidate, branch) != nil {
			continue
		}
		countOutput, err := gitOutput("-C", worktreePath, "rev-list", "--count", candidate+".."+branch)
		if err != nil {
			continue
		}
		var distance int
		fmt.Sscanf(strings.TrimSpace(countOutput), "%d", &distance)
		if bestDistance == -1 || distance < bestDistance {
			best = candidate
			bestDistance = distance
		}
	}
	return best
}

func gitOutput(args ...string) (string, error) {
	command := exec.Command("git", args...)
	output, err := command.Output()
	return string(output), err
}

func gitOutputOrEmpty(args ...string) string {
	output, err := gitOutput(args...)
	if err != nil {
		return ""
	}
	return output
}

func gitRun(args ...string) error {
	return runCommand(append([]string{"git"}, args...)...)
}

func cachedBranchNames() []string {
	output, err := gitOutput("for-each-ref", "--format=%(refname:short)", "refs/heads")
	if err != nil {
		return nil
	}
	return strings.Fields(output)
}

func runCommand(args ...string) error {
	if len(args) == 0 {
		return nil
	}
	command := exec.Command(args[0], args[1:]...)
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w\n%s", strings.Join(args, " "), err, string(output))
	}
	return nil
}

func worktreeDirty(path string) bool {
	command := exec.Command("git", "-C", path, "status", "--porcelain")
	output, err := command.Output()
	if err != nil {
		return true
	}
	return strings.TrimSpace(string(output)) != ""
}
