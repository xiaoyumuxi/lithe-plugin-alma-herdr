package catalog

// Port of origin src/lib/herdr/agentCommands.ts: what "/" offers in a
// pane's composer.

import (
	"sort"
	"strings"
)

// SlashCommand is HerdrSlashCommand.
type SlashCommand struct {
	Name        string
	Description string
	Hint        string
	// Source: builtin | command | skill | prompt.
	Source string
}

func builtin(name, desc string, hint ...string) SlashCommand {
	c := SlashCommand{Name: name, Description: desc, Source: "builtin"}
	if len(hint) > 0 {
		c.Hint = hint[0]
	}
	return c
}

// bundled is a skill that comes with the CLI.
func bundled(name, desc string, hint ...string) SlashCommand {
	c := builtin(name, desc, hint...)
	c.Source = "skill"
	return c
}

// claudeCommands are Claude Code's own (2.1.358's "/" list), then the skills
// that come with it.
var claudeCommands = []SlashCommand{
	builtin("add-dir", "Add a working directory", "<path>"),
	builtin("auto-mode-setup", "Teach auto mode about your environment"),
	builtin("autocompact", "Set how full the context gets before auto-summarizing"),
	builtin("background", "Send this session to the background and free the terminal"),
	builtin("branch", "Create a branch of the current conversation at this point"),
	builtin("btw", "Ask a side question without interrupting Claude", "<question>"),
	builtin("bug", "Report a bug or share your session"),
	builtin("cd", "Move this session to a new working directory", "<path>"),
	builtin("changelog", "View release notes"),
	builtin("clear", "Start a new session with empty context"),
	builtin("color", "Set the prompt bar color for this session"),
	builtin("compact", "Free up context by summarizing the conversation so far", "<instructions>"),
	builtin("config", "Open settings"),
	builtin("context", "Show what fills the context"),
	builtin("copy", "Copy the last response to clipboard (/copy 2 for the one before)"),
	builtin("diff", "Toggle the diff panel showing uncommitted changes"),
	builtin("effort", "Set the model's effort level", "<level>"),
	builtin("exit", "Exit the CLI"),
	builtin("export", "Export this session to a file or clipboard"),
	builtin("fast", "Toggle fast mode"),
	builtin("feedback", "Send feedback to Anthropic or report a bug"),
	builtin("focus", "Toggle focus view: just your prompt, summary, and response"),
	builtin("fork", "Copy this conversation into a new background session and keep working here"),
	builtin("goal", "Set a goal Claude checks before stopping", "<goal>"),
	builtin("help", "Show help and available commands"),
	builtin("hooks", "View hook configurations for tool events"),
	builtin("ide", "Manage IDE integrations and show status"),
	builtin("keybindings", "Open your keyboard shortcuts file"),
	builtin("list-agents", "List subagents, teammates, and other Claude sessions you can message"),
	builtin("login", "Switch Anthropic accounts"),
	builtin("logout", "Sign out from your Anthropic account"),
	builtin("mcp", "Manage MCP servers"),
	builtin("memory", "Edit CLAUDE.md files and memory settings"),
	builtin("mobile", "Show QR code to download the Claude mobile app"),
	builtin("model", "Switch to another model", "<model>"),
	builtin("output-style", "List output styles or switch to one"),
	builtin("permissions", "Manage allow and deny tool permission rules"),
	builtin("plan", "Turn on plan mode or view the plan"),
	builtin("plugin", "Manage Claude Code plugins"),
	builtin("powerup", "Learn Claude Code features in short lessons"),
	builtin("radio", "Listen to Claude FM lo-fi radio"),
	builtin("recap", "Generate a one-line session recap now"),
	builtin("reload-plugins", "Activate pending plugin changes in the current session"),
	builtin("reload-skills", "Pick up skills added or changed on disk during this session"),
	builtin("rename", "Rename the current conversation", "<name>"),
	builtin("rewind", "Restore earlier code, conversation, or both"),
	builtin("sandbox", "Configure the sandbox"),
	builtin("scroll-speed", "Adjust mouse wheel scroll speed"),
	builtin("skills", "List available skills"),
	builtin("status", "Show version, account, model, MCP servers, and setup warnings"),
	builtin("stickers", "Check Claude Code sticker availability"),
	builtin("subtask", "Send a subagent off with your full context; its result comes back here"),
	builtin("tasks", "View and manage this session's background work"),
	builtin("terminal-setup", "Set up Shift+Enter for newlines"),
	builtin("theme", "Change the theme"),
	builtin("tui", "Set the terminal UI renderer (classic | fullscreen)"),
	builtin("usage", "Show session cost, plan usage, and activity stats"),
	builtin("workflows", "Browse running and completed workflows"),
	builtin("init", "Initialize a new CLAUDE.md file with codebase documentation"),
	builtin("statusline", "Set up the status line"),
	builtin("doctor", "Health-check your setup and fix issues"),
	builtin("resume", "Resume a previous conversation"),
	bundled("batch", "Plan a large change; background agents each open a PR"),
	bundled("claude-api", "Build and debug apps that use the Claude API"),
	bundled("code-review", "Review the current diff or a PR for bugs", "<pr>"),
	bundled("dataviz", "Chart and dashboard design guidance"),
	bundled("debug", "Turn on debug logging and investigate problems"),
	bundled("deep-research", "Fan out web searches, check the sources and write a cited report"),
	bundled("fewer-permission-prompts", "Pre-approve safe read-only commands based on your usage"),
	bundled("insights", "Generate a report analyzing your Claude Code sessions"),
	bundled("loop", "Repeat a prompt or command on an interval (e.g. /loop 5m /foo)", "<interval> <prompt>"),
	bundled("plugin-authoring", "Write a mod: a live pane, view or behaviour change in Claude Code"),
	bundled("run", "Launch this project's app to see your change working"),
	bundled("run-skill-generator", "Create a skill that knows how to run this project's app"),
	bundled("security-review", "Complete a security review of the pending changes on the current branch"),
	bundled("simplify", "Clean up the changed code without changing behavior"),
	bundled("team-onboarding", "Help teammates ramp on Claude Code with a guide from your usage"),
	bundled("update-config", "Change settings: hooks, permissions, environment variables"),
	bundled("verify", "Try your change and report if it works"),
	bundled("workflow-authoring", "Load the reference for writing Workflow tool scripts"),
}

// codexCommands are Codex's own (0.180.0's "/" list).
var codexCommands = []SlashCommand{
	builtin("model", "Choose model and reasoning effort"),
	builtin("presets", "Run or save reusable prompts and slash commands"),
	builtin("ide", "Include current selection, open files, and other context from your IDE"),
	builtin("permissions", "Choose what Codex is allowed to do"),
	builtin("keymap", "Remap TUI shortcuts"),
	builtin("vim", "Toggle Vim mode for the composer"),
	builtin("experimental", "Toggle experimental features"),
	builtin("approve", "Approve one retry of a recent auto-review denial"),
	builtin("memories", "Configure memory use and generation"),
	builtin("skills", "Use skills to improve how Codex performs specific tasks"),
	builtin("import", "Import setup, this project, and recent chats from Claude Code"),
	builtin("hooks", "View and manage lifecycle hooks"),
	builtin("review", "Review my current changes and find issues", "<instructions>"),
	builtin("rename", "Rename the current thread", "<name>"),
	builtin("new", "Start a new chat during a conversation"),
	builtin("archive", "Archive this session"),
	builtin("delete", "Permanently delete this session"),
	builtin("resume", "Resume a saved chat"),
	builtin("fork", "Fork the current chat"),
	builtin("worktree", "Start or continue a conversation in a new worktree"),
	builtin("app", "Continue this session in the Desktop app"),
	builtin("init", "Create an AGENTS.md file with instructions for Codex"),
	builtin("compact", "Summarize conversation to prevent hitting the context limit"),
	builtin("config", "Configure Codex preferences"),
	builtin("recap", "Summarize the current conversation now"),
	builtin("plan", "Switch to Plan mode", "<prompt>"),
	builtin("voice", "Start or stop voice; use /voice settings to choose a voice"),
	builtin("goal", "Use persistent mode for long-running tasks", "<goal>"),
	builtin("persistent", "Enable persistent mode"),
	builtin("agents", "Open the agent command center"),
	builtin("side", "Start a side conversation", "<question>"),
	builtin("copy", "Copy the last response or part of it"),
	builtin("export", "Export the conversation as markdown"),
	builtin("raw", "Toggle raw scrollback mode for copy-friendly terminal selection"),
	builtin("tui", "Choose the TUI mode for the next launch"),
	builtin("diff", "Show git diff (including untracked files)"),
	builtin("mention", "Mention a file"),
	builtin("status", "Show current session configuration and token usage"),
	builtin("daemon", "Manage the local background server"),
	builtin("rc", "Manage remote control for the local background server"),
	builtin("warnings", "View retained warnings and diagnostic details"),
	builtin("cd", "Change the current working directory", "<path>"),
	builtin("pwd", "Show the current working directory"),
	builtin("title", "Configure which items appear in the terminal title"),
	builtin("statusline", "Configure which items appear in the status line"),
	builtin("theme", "Choose a syntax highlighting theme"),
	builtin("pets", "Choose or hide the terminal pet"),
	builtin("mcp", "List MCP tools, or log in to a server"),
	builtin("plugins", "Browse plugins"),
	builtin("logout", "Log out of Codex"),
	builtin("exit", "Exit Codex"),
	builtin("feedback", "Send logs to maintainers or save a ZIP"),
	builtin("ps", "List background terminals"),
}

// piCommands are pi's own (1.12.0's "/" list).
var piCommands = []SlashCommand{
	builtin("settings", "Open settings menu"),
	builtin("model", "Select model (opens selector UI)", "<provider/model>"),
	builtin("tree", "Navigate session tree (switch branches)"),
	builtin("thinking", "Set thinking level", "<level>"),
	builtin("scoped-models", "Enable/disable models for Ctrl+P cycling"),
	builtin("export", "Export session (HTML default, or specify path: .html/.jsonl)", "<path>"),
	builtin("import", "Import a JSONL session, preserving its ID and working directory", "<path>"),
	builtin("share", "Share session via a Radius artifact or a GitHub gist"),
	builtin("bug", "Report a bug to the Pi developers", "<description>"),
	builtin("copy", "Copy last agent message to clipboard"),
	builtin("name", "Set session display name", "<name>"),
	builtin("session", "Show session info and stats"),
	builtin("changelog", "Show changelog entries"),
	builtin("hotkeys", "Show all keyboard shortcuts"),
	builtin("fork", "Create a new fork from a previous user message"),
	builtin("clone", "Duplicate the current session at the current position"),
	builtin("trust", "Save project trust decision for future sessions"),
	builtin("login", "Configure provider authentication", "<provider>"),
	builtin("logout", "Remove provider authentication"),
	builtin("new", "Start a new session"),
	builtin("compact", "Manually compact the session context", "<instructions>"),
	builtin("resume", "Resume another session"),
	builtin("reload", "Reload keybindings, extensions, skills, prompts, themes, and context files"),
	builtin("quit", "Quit pi"),
	builtin("llama", "Manage llama.cpp router models"),
	builtin("mcp", "Manage MCP servers: sign in, reconnect, enable or disable, and change exposure"),
}

// ompCommands are oh-my-pi's own, all of them: one that opens a full-screen
// view of omp's is answered on the pane's screen (CommandShowsOnScreen).
var ompCommands = []SlashCommand{
	builtin("model", "Switch model for this session"),
	builtin("switch", "Switch model for this session only", "[model]"),
	builtin("new", "Start a new session"),
	builtin("clear", "Clear the conversation context in place, keeping the session"),
	builtin("compact", "Manually compact the session context"),
	builtin("handoff", "Summarize the session into a handoff document and compact in place", "[focus instructions]"),
	builtin("resume", "Resume a different session", "[session id]"),
	builtin("retry", "Retry the last failed agent turn"),
	builtin("plan", "Toggle plan mode (agent plans before executing)", "[prompt]"),
	builtin("goal", "Toggle goal mode (persistent autonomous objective for this session)"),
	builtin("btw", "Ask a side question", "[question]"),
	builtin("queue", "Queue a message for after the agent yields", "<message>"),
	builtin("fast", "Toggle fast service"),
	builtin("context", "Show estimated context usage breakdown"),
	builtin("usage", "Show provider usage and limits"),
	builtin("todo", "View or modify the agent's todo list"),
	builtin("rename", "Rename the current session (omit title to generate)", "[title]"),
	builtin("export", "Export session to HTML file", "[path]"),
	builtin("restart", "Restart omp with the same launch flags, resuming this session"),
	builtin("effort", "Set reasoning effort (thinking level) for this session", "[level]"),
	builtin("loop", "Toggle loop mode: the next prompt re-submits after every yield", "[count]"),
	builtin("guided-goal", "Have the agent interview you in chat, then set up goal mode"),
	builtin("plan-review", "Re-open the plan review for the latest plan (plan mode only)"),
	builtin("vibe", "Toggle vibe mode (persistent fast/good worker sessions; read-only toolset)"),
	builtin("ultrafast", "Toggle Ultrafast service on supported OpenAI-family models"),
	builtin("slow", "Toggle slow mode (flex tier, lower priority)"),
	builtin("skillful", "Toggle listing available skills in the system prompt (session only)"),
	builtin("extended-context", "Toggle extended context windows"),
	builtin("computer", "Toggle computer use for this session"),
	builtin("advisor", "Toggle the advisor (a second model that reviews each turn and injects notes)"),
	builtin("force", "Force next turn to use a specific tool", "<tool>"),
	builtin("schedule", "Send a prompt later: after a duration, at a time, or when the rate limit resets"),
	builtin("pause", "Freeze all agents (main, subagents, advisor) until resumed"),
	builtin("tan", "Run a full background agent on tangential work"),
	builtin("cleanse", "Detect and fix project diagnostics with parallel subagents"),
	builtin("omfg", "Forge a rule from a complaint to stop a recurring behavior"),
	builtin("ratchet", "Build (or reuse) an eval for an LLM flow, then hillclimb it unattended"),
	builtin("commit", "Commit only the changes this agent and its subagents made"),
	builtin("prewalk", "Arm, restart, or cancel a one-shot model handoff"),
	builtin("modelpreset", "Save and switch model presets (role models + thinking level)"),
	builtin("sampling", "Show or set sampling overrides for this session (provider support varies)"),
	builtin("fresh", "Reset provider stream state without changing the local transcript"),
	builtin("shake", "Drop heavy content from context (tool results, large blocks)"),
	builtin("delete", "Delete the current session and start a new one"),
	builtin("branch", "Rewind to a previous message in a new session, keeping this one unchanged"),
	builtin("fork", "Fork this session, or open it in a multiplexer pane or window"),
	builtin("tree", "Navigate session tree (switch branches)"),
	builtin("pin", "Pin or unpin a session at the top of the resume list"),
	builtin("unpin", "Unpin a session from the top of the resume list"),
	builtin("move", "Move the current session to a different directory", "<path>"),
	builtin("wt", "Move this session into a new worktree, changes included"),
	builtin("add-dir", "Add a workspace directory to this session (multi-root)", "<path>"),
	builtin("remove-dir", "Remove a workspace directory from this session", "<path>"),
	builtin("dirs", "List this session's workspace directories"),
	builtin("session", "Session management commands"),
	builtin("jobs", "Show async background jobs status"),
	builtin("tools", "Show tools currently visible to the agent"),
	builtin("memory", "Inspect and operate memory maintenance"),
	builtin("secrets", "Manage saved and session secrets (list, add, rm)"),
	builtin("mcp", "Manage MCP servers (add, list, remove, test)"),
	builtin("ssh", "Manage SSH hosts (add, list, remove)"),
	builtin("skills", "Search, install, and update registry skills; review learned skills"),
	builtin("plugins", "View and manage installed plugins"),
	builtin("marketplace", "Manage marketplace plugin sources and installed plugins"),
	builtin("reload-plugins", "Reload plugin skills, commands, agents, and MCP"),
	builtin("extensions", "Open Extension Control Center dashboard"),
	builtin("agents", "Open the agents hub (per-agent model, prewalk, and advisor)"),
	builtin("hub", "Open the live Agent Hub (subagents, including finished ones)"),
	builtin("git", "Open the git UI (split diff viewer, staging, commit composer)"),
	builtin("local", "Open a session local:// file in $EDITOR (picker when no name given)", "[name]"),
	builtin("copy", "Pick text or code from the conversation to copy"),
	builtin("open", "Open the last link from the conversation in your browser"),
	builtin("dump", "Copy session transcript to clipboard (and write LLM request JSON to tmp)"),
	builtin("share", "Share session via an encrypted link (share server or secret gist)"),
	builtin("collab", "Share this session live via a relay"),
	builtin("join", "Join a shared collab session"),
	builtin("leave", "Leave the collab session"),
	builtin("trace", "Open this session's trace in the stats dashboard"),
	builtin("stats", "Launch the local stats dashboard"),
	builtin("security", "Plan, run, inspect, import, and compare security scans"),
	builtin("live", "Start Codex-backed realtime voice mode"),
	builtin("record", "Start or stop recording this screen to a replayable file (omp play)"),
	builtin("browser", "Toggle browser eval-prelude headless vs visible mode"),
	builtin("forget-approvals", "Forget every file and folder approval Ask and remember has recorded"),
	builtin("debug", "Open debug tools selector"),
	builtin("settings", "Open settings menu"),
	builtin("setup", "Open provider setup"),
	builtin("login", "Login with OAuth provider"),
	builtin("logout", "Logout from OAuth provider"),
	builtin("hotkeys", "Show all keyboard shortcuts"),
	builtin("changelog", "Show changelog entries"),
	builtin("quit", "Quit omp"),
}

// openCodeCommands are OpenCode's own (2.6.7's "/" list).
var openCodeCommands = []SlashCommand{
	builtin("agents", "Switch agent"),
	builtin("automation", "Create, list, update, pause, resume or delete an automation"),
	builtin("btw", "One-shot answer from the session's context without adding to it", "<question>"),
	builtin("cd", "Change working directory", "<path>"),
	builtin("clear", "Clear session"),
	builtin("compact", "Compact session"),
	builtin("connect", "Connect an integration"),
	builtin("copy", "Copy last assistant message"),
	builtin("debug", "View debug info"),
	builtin("diff", "Open diff viewer"),
	builtin("editor", "Open editor"),
	builtin("exit", "Exit the app"),
	builtin("export", "Export session transcript"),
	builtin("fork", "Fork session"),
	builtin("goal", "Keep working until an objective is met", "<objective>"),
	builtin("help", "Help"),
	builtin("highlights", "Show release highlights"),
	builtin("init", "Guided AGENTS.md setup"),
	builtin("mcps", "MCP servers"),
	builtin("models", "Switch model"),
	builtin("new", "New session"),
	builtin("open", "Open session or project"),
	builtin("pair", "Pair device"),
	builtin("plugins", "Plugins"),
	builtin("reload", "Reload configuration"),
	builtin("rename", "Rename session"),
	builtin("review", "Review changes, uncommitted ones by default", "<commit|branch|pr>"),
	builtin("sessions", "Switch session"),
	builtin("settings", "Open settings"),
	builtin("skills", "Skills"),
	builtin("stats", "Usage statistics"),
	builtin("status", "View status"),
	builtin("terminal", "New terminal"),
	builtin("themes", "Switch theme"),
	builtin("timeline", "Jump to message"),
	builtin("undo", "Undo previous message"),
	builtin("update", "Update OpenCode"),
	builtin("usage", "View usage"),
	builtin("variants", "Switch model variant"),
	builtin("worktrees", "Manage workspaces"),
}

// agyCommands are Antigravity CLI's own (agy 1.6.4's "/" list); its
// skills follow them in agy's list but are each user's own.
var agyCommands = []SlashCommand{
	builtin("add-dir", "Add a directory to the workspace"),
	builtin("agents", "List available custom agents"),
	builtin("artifact", "View and review artifacts"),
	builtin("btw", "Ask a side question without interrupting the current task"),
	builtin("changelog", "Show release notes and changes"),
	builtin("clear", "Clear conversation and start a new one"),
	builtin("codesearch", "Search code in the workspace (usage: /codesearch <query>)"),
	builtin("config", "Open settings panel"),
	builtin("context", "Visualize current context usage"),
	builtin("copy", "Copy the last planner response to the clipboard, the n-th with '/copy n', or the /btw answer with '/copy btw'"),
	builtin("credits", "Show remaining G1 credits and purchase link"),
	builtin("detach", "Detach from the shared CLI server, leaving active sessions running"),
	builtin("diff", "View uncommitted changes and per-turn diffs"),
	builtin("effort", "Set the reasoning effort"),
	builtin("exit", "Exit the CLI"),
	builtin("feedback", "Submit qualitative feedback to improve the agent"),
	builtin("fork", "Create a branch of the current conversation at this point, optionally specifying a project ID to fork into"),
	builtin("help", "Show available commands and keybindings"),
	builtin("hooks", "Manage hook configurations for tool events"),
	builtin("keybindings", "Set custom keybindings"),
	builtin("logout", "Log out"),
	builtin("mcp", "Manage MCP servers"),
	builtin("model", "Set a model, or run a single prompt on another model"),
	builtin("open", "Open a file or view opened/edited files"),
	builtin("permissions", "Manage tool permissions"),
	builtin("plugin", "Manage, discover, install, uninstall, enable, and disable plugins"),
	builtin("projects", "Create and edit projects"),
	builtin("record", "Dictate a prompt using your microphone"),
	builtin("remote-control", "Turn on remote control for this session (off to disable)"),
	builtin("rename", "Rename the current conversation"),
	builtin("resume", "Browse and resume past conversations"),
	builtin("rewind", "Rewind conversation to a previous message"),
	builtin("skills", "List available skills"),
	builtin("statusline", "Toggle the statusline"),
	builtin("tasks", "View background tasks"),
	builtin("theme", "Select or customize the CLI color scheme"),
	builtin("thinking", "Toggle streaming the model's full thinking in the transcript"),
	builtin("title", "Toggle custom terminal window title"),
	builtin("upgrade", "Show your plan and open the page to upgrade it"),
	builtin("usage", "View model quota usage"),
	builtin("voice", "Dictate a prompt or talk with the agent by voice"),
	builtin("goal", "Run until the specified goal is completely finished."),
	builtin("compact", "Compact the conversation now (summarize history to free up the context window)."),
	builtin("schedule", "Run an instruction on a recurring schedule or as a one-time timer."),
	builtin("browser", "Invoke a browser agent for web tasks."),
	builtin("plan", "Plan carefully before executing a task."),
	builtin("grill-me", "Interview me to align on a plan."),
	builtin("teamwork", "Invoke a team of agents to autonomously tackle large projects."),
	builtin("learn", "Reflect on recent successes or corrections to capture reusable skills or rules."),
	builtin("boost", "Invoke the Boost multi-agent orchestrator for complex tasks."),
	bundled("agy-customizations", "Comprehensive guide and reference for the Antigravity Customization System."),
	bundled("antigravity-guide", "Guide and live docs workflow for Google Antigravity."),
	bundled("run-workflow", "How to write and run a dynamic workflow script."),
}

// BuiltinSlashCommands is what the "/" list of agent has by itself.
func BuiltinSlashCommands(agent string) []SlashCommand {
	switch agent {
	case "claude":
		return claudeCommands
	case "codex":
		return codexCommands
	case "pi":
		return piCommands
	case "omp":
		return ompCommands
	case "agy":
		return agyCommands
	case "opencode":
		return openCodeCommands
	}
	return nil
}

// MergeSlashCommands is mergeSlashCommands.
func MergeSlashCommands(builtins, own []SlashCommand) []SlashCommand {
	mine := map[string]bool{}
	for _, c := range own {
		mine[c.Name] = true
	}
	out := make([]SlashCommand, 0, len(builtins)+len(own))
	for _, c := range builtins {
		if !mine[c.Name] {
			out = append(out, c)
		}
	}
	return append(out, own...)
}

// MatchSlashCommands is matchSlashCommands.
func MatchSlashCommands(commands []SlashCommand, query string) []SlashCommand {
	q := strings.ToLower(query)
	if q == "" {
		return commands
	}
	rank := func(c SlashCommand) int {
		n := strings.ToLower(c.Name)
		if strings.HasPrefix(n, q) {
			return 0
		}
		for _, part := range strings.Split(n, ":") {
			if strings.HasPrefix(part, q) {
				return 0
			}
		}
		if strings.Contains(n, q) {
			return 1
		}
		if strings.Contains(strings.ToLower(c.Description), q) {
			return 2
		}
		return 3
	}
	type ranked struct {
		c SlashCommand
		r int
	}
	var list []ranked
	for _, c := range commands {
		if r := rank(c); r < 3 {
			list = append(list, ranked{c, r})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].r < list[j].r })
	out := make([]SlashCommand, len(list))
	for i, x := range list {
		out[i] = x.c
	}
	return out
}
