// Command runner is installed on a person's computer, where it will start coding tools.
// For now it connects the computer to a workspace and keeps it online.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"workbench/internal/buildinfo"
	"workbench/internal/prices"
	"workbench/internal/runner"
	"workbench/internal/runner/programs"
	"workbench/internal/runner/tool"
	"workbench/internal/runner/workspace"
)

// openCodeUsage is only shown by a runner that may start OpenCode.
const openCodeUsage = `  opencode           show which AI service answers OpenCode on this computer
  opencode <address> <model>
                     choose one that runs on this computer, or OpenAI or Google
  opencode --delete  take that back
  opencode key <openai or google>
                     save or replace this company's API key for OpenCode
  opencode key --delete
                     delete it from this computer
`

const usageFormat = `usage: %s <command>

  connect <address>  connect this computer to a workspace, and stay online
  run                go online again, for example after a restart
  allow <project> <folder>
                     let agents work on a project in a copy of this folder
  forbid <project>   withdraw approval for this project's folder
  folders            list the allowed folders, and check them again
  check              say whether Git and Claude Code are ready for agents
  rules <project>    show what an agent may do there, such as running tests.
                     With --change, choose it
  rules              show how long agents may work on this computer, and what
                     they may cost. With --change, choose it
  coding-tools       list the AI programs agents can use on this computer,
                     and which are connected
  coding-tools connect [name]
                     let agents use one or all. It asks about each one
  coding-tools disconnect <name>
                     take that back. An API key stays saved
  tools              list the programs that your agents can use as tools
  tools add <name> <program> [arguments]
                     add one, or allow it again after a change. It shows
                     everything first, and asks
  tools show <name>  list what it can do, and what your agents may do with that
  tools set <name> <action> <allowed, approval or blocked>
                     choose that for one action
  tools remove <name>
                     take a program away again
  copies             list the copies that agents have worked in, and how much
                     room they use. With --remove <copy>, remove one. It asks
                     before anything goes that is on no branch
  status             say which server and workspace this computer belongs to
  disconnect         end the connection for good
  version            print the version
  help [command]     show this list or help for one command

Use https unless the server runs on this computer. For localhost and loopback
addresses such as 127.0.0.1 and [::1], http works too.
For other http addresses, use connect --insecure only on a network you trust.`

// keyUsage is only shown by a runner that may start the real Claude Code.
const keyUsage = `  key                save your API key for Claude Code, or replace it
  key --delete       delete it from this computer
`

// kimiUsage is only shown by a runner that may start Kimi.
const kimiUsage = `  kimi key           save your API key of Moonshot AI for Kimi, or replace it
  kimi key --delete  delete it from this computer
`

// help is the list of commands that this runner has.
func help() string {
	usage := fmt.Sprintf(usageFormat, runner.ProgramName())
	more := ""
	if tool.IsReal() {
		more += keyUsage
		if tool.CodexIsOn() {
			more += "  codex-sign-in <ticket> [--cancel]\n                     sign in with ChatGPT for a ticket or cancel an unused sign-in\n"
			more += "  codex-approve <ticket>\n                     approve one ticket with a remembered ChatGPT sign-in\n"
			more += "  codex-forget       forget the remembered sign-in for this connection\n"
		}
	}
	if tool.OpenCodeIsOn() {
		more += openCodeUsage
	}
	if tool.KimiIsOn() {
		more += kimiUsage
	}
	const next = "  status  "
	return strings.Replace(usage, next, more+next, 1)
}

// commandHelp reads the same rows people see, including continuation lines.
// Only names from those rows can appear in a suggestion.
func commandHelp(word string) (usage, suggestion string) {
	for _, c := range word {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && c != '-' {
			return "", ""
		}
	}
	_, rows, _ := strings.Cut(help(), "\n\n")
	rows, _, _ = strings.Cut(rows, "\n\n")
	var selected strings.Builder
	match := false
	for line := range strings.SplitSeq(rows, "\n") {
		if !strings.HasPrefix(line, "   ") {
			name := strings.Fields(line)[0]
			match = name == word
			if !match && near(word, name) {
				suggestion = name
			}
		}
		if match {
			selected.WriteString(line)
			selected.WriteByte('\n')
		}
	}
	return selected.String(), suggestion
}

func unknownCommand(stderr io.Writer, word string) int {
	_, suggestion := commandHelp(word)
	fmt.Fprintf(stderr, "unknown command\nusage: %s help  (full list)\n", runner.ProgramName())
	if suggestion != "" {
		fmt.Fprintf(stderr, "Did you mean %s?\n", suggestion)
	}
	return 2
}

func main() {
	if home, err := os.UserHomeDir(); err == nil && runtime.GOOS != "windows" {
		os.Setenv("PATH", programs.WiderPath(os.Getenv("PATH"), home))
	}
	// Before we catch Ctrl+C. Here our program turns into the agent's, and a stop in that moment must end it: it comes only once.
	if slices.Equal(os.Args[1:], []string{runner.HelperCommand}) {
		os.Exit(runner.Helper())
	}
	endings := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // nohup ignores it, so that the program goes on
		endings = append(endings, syscall.SIGHUP) // the window or the connection of the terminal has closed
	}
	ctx, stop := signal.NotifyContext(context.Background(), endings...)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run does the work and returns the exit code: 0 for success, 1 if it failed, 2 for wrong use.
// It is separate from main so that tests can call it.
func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 2 && args[0] == workspace.Command {
		return workspace.Pass(args[1], stdin, stdout)
	}
	if len(args) == 0 {
		fmt.Fprintln(stderr, help())
		return 2
	}
	command, args := args[0], args[1:]
	wrongUse := func(problem string) int {
		usage, _ := commandHelp(command)
		fmt.Fprint(stderr, usage, problem)
		return 2
	}
	if slices.Contains([]string{"help", "--help", "-h"}, command) {
		switch len(args) {
		case 0:
			fmt.Fprintln(stdout, help())
		case 1:
			usage, _ := commandHelp(args[0])
			if usage == "" {
				return unknownCommand(stderr, args[0])
			}
			fmt.Fprint(stdout, usage)
		default:
			command = "help"
			return wrongUse("help takes at most one command\n")
		}
		return 0
	}
	forApp := false // the desktop app adds --app. It isn't in the usage text, because it's no use to people
	if at := slices.Index(args, "--app"); at >= 0 && command != "version" && command != "disconnect" && command != "tools" {
		forApp, args = true, slices.Delete(slices.Clone(args), at, at+1)
	}
	insecure := false
	if command == "connect" {
		var rest []string
		for _, arg := range args {
			if arg == "--insecure" {
				insecure = true
			} else {
				rest = append(rest, arg)
			}
		}
		// The text isn't repeated, because an address may contain a password.
		if len(rest) != 1 || strings.HasPrefix(rest[0], "-") {
			return wrongUse("connect needs one address\n")
		}
		if forApp && insecure {
			return wrongUse("--insecure doesn't work together with --app\n")
		}
		args = rest
	} else if command == "allow" && len(args) != 2 {
		return wrongUse("allow needs a project, such as APP, and its folder\n")
	} else if command == "copies" && len(args) > 0 && (forApp || len(args) != 2 || args[0] != "--remove") {
		return wrongUse("after copies comes nothing, or --remove and the name of a copy\n")
	} else if command == "coding-tools" && !goodCodingTools(args) {
		return wrongUse("after coding-tools comes nothing, connect, or disconnect with a name\n")
	} else if command == "tools" && !goodTools(args) {
		return wrongUse("after tools comes nothing, or add, show, set or remove as shown above\n")
	} else if command == "opencode" && tool.OpenCodeIsOn() && len(args) > 0 && args[0] == "key" && !goodOpenCodeKey(args) {
		return wrongUse("Never write a key into a command, because the terminal remembers it.\nIf you did, delete that key at its company.\nRun only: " + runner.ProgramName() + " opencode key openai, or google, or --delete\n")
	} else if command == "opencode" && tool.OpenCodeIsOn() && !goodOpenCode(args, forApp) {
		return wrongUse("use opencode alone, with --delete, an address and model, or key and a company\n")
	} else if command == "kimi" && tool.KimiIsOn() && !slices.Equal(args, []string{"key"}) && !slices.Equal(args, []string{"key", "--delete"}) {
		return wrongUse("Never write a key into a command, because the terminal remembers it.\nIf you did, delete that key at https://platform.kimi.ai.\nRun only: " + runner.ProgramName() + " kimi key, or kimi key --delete\n")
	} else if command == "forbid" && len(args) != 1 {
		return wrongUse("forbid needs a project, such as APP\n")
	} else if command == "rules" && (forApp && slices.Contains(args, "--change") || len(args) > 2 || len(args) == 2 && (args[0] == "--change" || args[1] != "--change")) {
		return wrongUse("after rules comes a project, such as APP, or nothing, and perhaps --change\n")
	} else if command == "key" && len(args) > 0 && !slices.Equal(args, []string{"--delete"}) {
		return wrongUse("Never write a key into a command, because the terminal remembers it.\nIf you did, delete that key at https://platform.claude.com.\nRun only: " + runner.ProgramName() + " key\n")
	} else if slices.Contains([]string{"run", "folders", "check", "status", "disconnect", "version"}, command) && len(args) > 0 {
		return wrongUse(command + " needs nothing after it\n")
	}

	var do func(r *runner.Runner) error
	switch command {
	case "codex-sign-in", "codex-approve", "codex-forget":
		if !tool.IsReal() || !tool.CodexIsOn() {
			return unknownCommand(stderr, command)
		}
		switch command {
		case "codex-forget":
			if forApp || len(args) != 0 {
				return wrongUse("run codex-forget in a terminal with nothing after it\n")
			}
			do = func(r *runner.Runner) error { return r.CodexForget(ctx) }
		case "codex-approve":
			if forApp || len(args) != 1 {
				return wrongUse("give one ticket number, such as APP-1, in the terminal\n")
			}
			do = func(r *runner.Runner) error { return r.CodexApprove(ctx, args[0]) }
		default:
			if forApp || len(args) != 1 && !(len(args) == 2 && args[1] == "--cancel") {
				return wrongUse("give one ticket number, such as APP-1, in the terminal\n")
			}
			do = func(r *runner.Runner) error { return r.CodexLogin(ctx, args[0], len(args) == 2) }
		}
	case "opencode":
		if !tool.OpenCodeIsOn() {
			return unknownCommand(stderr, command)
		}
		switch {
		case len(args) == 0:
			do = func(r *runner.Runner) error { return r.ShowOpenCodeAI(ctx) }
		case args[0] == "key" && args[1] == "--delete":
			do = func(r *runner.Runner) error { return r.DeleteCompanyKey(ctx) }
		case args[0] == "key":
			do = func(r *runner.Runner) error { return r.EnterCompanyKey(ctx, prices.Company(args[1])) }
		case len(args) == 1:
			do = func(r *runner.Runner) error { return r.ForgetOpenCodeAI(ctx) }
		default:
			do = func(r *runner.Runner) error { return r.ChooseOpenCodeAI(ctx, args[0], args[1]) }
		}
	case "kimi":
		if !tool.KimiIsOn() {
			return unknownCommand(stderr, command)
		}
		do = func(r *runner.Runner) error { return r.EnterKimiKey(ctx) }
		if len(args) == 2 {
			do = func(r *runner.Runner) error { return r.DeleteKimiKey(ctx) }
		}
	case "version":
		fmt.Fprintln(stdout, runner.ProgramName(), buildinfo.Version)
		return 0
	case "status":
		do = (*runner.Runner).Status
	case "run":
		do = func(r *runner.Runner) error { return r.Run(ctx) }
	case "allow":
		do = func(r *runner.Runner) error { return r.Allow(ctx, args[0], args[1]) }
	case "forbid":
		do = func(r *runner.Runner) error { return r.Forbid(ctx, args[0]) }
	case "folders":
		do = func(r *runner.Runner) error { return r.Folders(ctx) }
	case "tools":
		do = func(r *runner.Runner) error { return r.Tools(ctx) }
		if len(args) > 0 {
			switch args[0] {
			case "add":
				do = func(r *runner.Runner) error { return r.AddTool(ctx, args[1], args[2], args[3:]) }
			case "show":
				do = func(r *runner.Runner) error { return r.ShowTool(ctx, args[1]) }
			case "set":
				do = func(r *runner.Runner) error { return r.SetTool(ctx, args[1], args[2], args[3]) }
			case "remove":
				do = func(r *runner.Runner) error { return r.RemoveTool(ctx, args[1]) }
			}
		}
	case "coding-tools":
		do = func(r *runner.Runner) error { return r.CodingTools(ctx) }
		if len(args) > 0 {
			switch args[0] {
			case "connect":
				do = func(r *runner.Runner) error { return r.ConnectCodingTools(ctx, args[1:]...) }
			case "disconnect":
				do = func(r *runner.Runner) error { return r.DisconnectCodingTool(ctx, args[1]) }
			}
		}
	case "copies":
		do = (*runner.Runner).Copies
		if len(args) > 0 {
			do = func(r *runner.Runner) error { return r.RemoveCopy(ctx, args[1]) }
		}
	case "check":
		do = func(r *runner.Runner) error { return r.Check(ctx) }
	case "rules":
		do = func(r *runner.Runner) error { return r.Rules(ctx, args[0], len(args) == 2) }
		if len(args) == 0 || args[0] == "--change" {
			do = func(r *runner.Runner) error { return r.Limits(ctx, len(args) == 1) }
		}
	case "key":
		do = func(r *runner.Runner) error { return r.EnterKey(ctx) }
		if len(args) > 0 {
			do = func(r *runner.Runner) error { return r.DeleteKey(ctx) }
		}
	case "disconnect":
		do = func(r *runner.Runner) error { return r.Disconnect(ctx) }
	case "connect":
		do = func(r *runner.Runner) error { return r.Connect(ctx, args[0], insecure) }
	default:
		// Not repeated: people forget the word connect, and an address may contain a password.
		return unknownCommand(stderr, command)
	}
	r, err := runner.New(stdin, stdout)
	if err == nil {
		if self, problem := os.Executable(); problem != nil {
			fmt.Fprintln(stderr, "The runner couldn't find its own program. Check where you installed it.")
		} else {
			r.Helper = []string{self, runner.HelperCommand}
		}
	}
	if err == nil && forApp {
		if r.ForApp(ctx, command, args...) != nil {
			return 1 // the app has the reason already
		}
		return 0
	}
	if err == nil {
		r.Diagnostics = stderr
		err = do(r)
	}
	if err != nil {
		fmt.Fprintln(stderr, runner.TerminalProblem(err))
		return 1
	}
	return 0
}

// goodOpenCode says if the words after opencode make sense. The app never sends an address here, because it has a form for that.
func goodOpenCode(args []string, forApp bool) bool {
	return len(args) == 0 || len(args) == 1 && args[0] == "--delete" || len(args) == 2 && !strings.HasPrefix(args[0], "-") && (!forApp || args[0] == "key")
}

// goodOpenCodeKey keeps everything else out of the command, because it could be a key.
func goodOpenCodeKey(args []string) bool {
	return len(args) == 2 && slices.Contains([]string{string(prices.OpenAI), string(prices.Google), "--delete"}, args[1])
}

// goodCodingTools says if the words after coding-tools make sense.
func goodCodingTools(args []string) bool {
	if len(args) == 0 || args[0] == "connect" {
		return len(args) <= 2
	}
	return len(args) == 2 && args[0] == "disconnect"
}

// goodTools says if the words after tools make sense. What a program gets as arguments is not ours to judge here.
func goodTools(args []string) bool {
	if len(args) == 0 {
		return true
	}
	switch args[0] {
	case "add":
		return len(args) >= 3
	case "show", "remove":
		return len(args) == 2
	case "set":
		return len(args) == 4 && slices.Contains([]string{"allowed", "approval", "blocked"}, args[3])
	}
	return false
}
