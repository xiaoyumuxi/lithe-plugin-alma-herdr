package ui

import "alma-herdr/catalog"

// demoCatalog is what the CLIs of the demo offer, so that it needs none of them.
type demoCatalog struct{}

// Catalog is what the views ask instead of the CLIs on this computer.
func (d *DemoStore) Catalog() agentCatalog { return demoCatalog{} }

func (demoCatalog) Launch(agent, _ string) catalog.AgentLaunch {
	switch agent {
	case "claude":
		return catalog.AgentLaunch{Models: []catalog.AgentModel{
			{ID: "opus", Label: "Opus 4.5", Description: "Most capable for complex work"},
			{ID: "sonnet", Label: "Sonnet 4.5", Description: "Best for everyday tasks"},
			{ID: "haiku", Label: "Haiku 4.5", Description: "Fastest for quick answers"},
		}}
	case "codex":
		levels := []string{"low", "medium", "high", "xhigh"}
		return catalog.AgentLaunch{Models: []catalog.AgentModel{
			{ID: "gpt-5.3-codex", Label: "GPT-5.3 Codex", Description: "Latest frontier agentic coding model", Efforts: levels, HasEfforts: true, DefaultEffort: "medium"},
			{ID: "gpt-5.2", Label: "GPT-5.2", Description: "Balances speed and reasoning", Efforts: levels, HasEfforts: true, DefaultEffort: "medium"},
		}}
	case "agy":
		return catalog.AgentLaunch{Models: []catalog.AgentModel{
			{ID: "gemini-3-pro-high", Label: "Gemini 3 Pro (High)"},
			{ID: "gemini-3-pro-low", Label: "Gemini 3 Pro (Low)"},
			{ID: "gemini-3-flash", Label: "Gemini 3 Flash"},
		}}
	case "pi", "omp":
		levels := []string{"off", "low", "medium", "high"}
		return catalog.AgentLaunch{Models: []catalog.AgentModel{
			{ID: "anthropic/claude-sonnet-4-5", Group: "anthropic", Efforts: levels, HasEfforts: true},
			{ID: "anthropic/claude-haiku-4-5", Group: "anthropic", Efforts: levels, HasEfforts: true},
			{ID: "openai/gpt-5.2", Group: "openai", Efforts: levels, HasEfforts: true},
		}}
	}
	return catalog.AgentLaunch{}
}

func (demoCatalog) Commands(agent, _ string) []catalog.SlashCommand {
	own := []catalog.SlashCommand{
		{Name: "release", Description: "Cut a release and write its notes", Hint: "<version>", Source: "command"},
	}
	if agent != "codex" && agent != "opencode" {
		text, _ := catalog.SkillText(agent, "review-pr")
		own = append(own, catalog.SlashCommand{Name: text[1:], Description: "Review a pull request", Hint: "<number>", Source: "skill"})
	}
	return catalog.MergeSlashCommands(catalog.BuiltinSlashCommands(agent), own)
}

func (demoCatalog) Skills(string, string) []catalog.SlashCommand {
	return []catalog.SlashCommand{
		{Name: "review-pr", Description: "Review a pull request", Source: "skill"},
		{Name: "skill-creator", Description: "Create or update a skill", Source: "skill"},
		{Name: "release-notes", Description: "Write release notes from the merged pull requests", Source: "skill"},
	}
}

func (demoCatalog) Subagents(agent, _ string) []catalog.SlashCommand {
	switch agent {
	case "claude":
		return []catalog.SlashCommand{
			{Name: "Explore", Description: "Read-only search agent for broad fan-out searches"},
			{Name: "Plan", Description: "Software architect for implementation plans"},
			{Name: "code-reviewer", Description: "Reviews a diff for correctness"},
		}
	case "opencode":
		return []catalog.SlashCommand{
			{Name: "general", Description: "Researches complex questions and runs multi-step tasks"},
			{Name: "explore", Description: "Searches a codebase and answers questions about it"},
		}
	}
	return nil
}
