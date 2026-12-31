## What it does

- **Chat and terminal in one**: the chat reads the session files your CLIs write, and the Terminal view is the CLI itself, with up to 2,000 lines to scroll back. Approvals show up as cards you can answer in the chat.
- **All conversations in one list**: what waits for you, what is at work, and the rest by day, for every folder on this computer. Older conversations can be continued. Filter the list by workspace, or mark a conversation as done to fold it away until something new happens in it.
- **`/`, `@` and `$` for every agent**: commands, files, skills and subagents, put into the message the way each CLI reads them.
- **Usage limits**: the list shows what is left of each account's quota. A conversation that a limit stopped goes on by itself once the limit is lifted, unless you turn that off.
- **Pictures, commands and diffs** show in the conversation, and you can paste files and screenshots.
- **AI translation**: optionally translate the agent's thinking and replies into the interface language, replacing the text or showing both, through the AI provider configured in Lithe.

## Getting started

1. Install at least one of the CLIs and sign in to it.
2. Open a project you trust and choose **Alma** on the left tool window bar.
3. Pick a conversation, or start one with **New chat**. It opens in an editor tab; the button in its header moves it beside the editor.

## Good to know

- Models, sign-in, MCP servers and hooks are those of your own CLIs. The plugin calls no model API itself and does not read, store or refresh sign-in tokens; AI translation is off by default and asks Lithe's configured AI provider for the shown blocks.
- With herdr-core installed, a CLI keeps running after you close Lithe, until it is put to sleep or you archive or remove its conversation. A CLI that has been idle for 30 minutes is put to sleep, and your next message resumes the conversation. Choose another time, or turn this off, in the list's More menu. Without it, closing the project ends the CLI.
- Based on Herdr of [Alma](https://github.com/yetone/alma) (MIT License).
