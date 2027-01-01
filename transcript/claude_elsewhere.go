package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Claude keeps conversations outside ~/.claude too: every Cowork session of
// Claude Desktop has a config folder of its own in the app's data, and a Claude
// started with another CLAUDE_CONFIG_DIR, as some desktop builds are, writes
// there. The folders are found by what is in them, since each build of the app
// names its data folder differently. `claude --resume` finds none of these
// conversations, so they can only be read.

// coworkSessions is the folder of an app's data with the Cowork sessions, as
// <account>/<organization>/<session>/.claude.
const coworkSessions = "local-agent-mode-sessions"

// ClaudeDesktop is the Origin of a Cowork session.
const ClaudeDesktop = "Claude Desktop"

// maxCoworkRecord bounds what is read of Desktop's record of a session.
const maxCoworkRecord = 8 * mb

// claudeElsewhere lists the config folders besides those claude itself uses here.
func claudeElsewhere(opts DiscoverOptions) []string {
	home := resolveHome(opts.HomeDir)
	if home == "" {
		return nil
	}
	var own []os.FileInfo // links to these are the same conversations again
	for _, root := range claudeProjectRoots(opts) {
		if fi, err := os.Stat(root); err == nil {
			own = append(own, fi)
		}
	}
	var out []string
	add := func(dir string) {
		fi, err := os.Stat(filepath.Join(dir, "projects"))
		if err != nil || !fi.IsDir() {
			return
		}
		for _, known := range own {
			if os.SameFile(known, fi) {
				return
			}
		}
		own = append(own, fi)
		out = append(out, dir)
	}
	for _, name := range subfolders(home) {
		if strings.HasPrefix(name, ".claude") {
			add(filepath.Join(home, name))
		}
	}
	local := filepath.Join(home, "AppData", "Local")
	data := []string{
		filepath.Join(home, "Library", "Application Support"),
		filepath.Join(home, ".config"),
		filepath.Join(home, "AppData", "Roaming"),
		local,
	}
	// Installed as an MSIX package, the app has its data in the package's folder.
	for _, name := range claudeFolders(filepath.Join(local, "Packages")) {
		cache := filepath.Join(local, "Packages", name, "LocalCache")
		data = append(data, filepath.Join(cache, "Roaming"), filepath.Join(cache, "Local"))
	}
	for _, dir := range data {
		for _, app := range claudeFolders(dir) {
			sessions := filepath.Join(dir, app, coworkSessions)
			for _, account := range subfolders(sessions) {
				for _, org := range subfolders(filepath.Join(sessions, account)) {
					for _, session := range subfolders(filepath.Join(sessions, account, org)) {
						add(filepath.Join(sessions, account, org, session, ".claude"))
					}
				}
			}
		}
	}
	return out
}

func subfolders(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			out = append(out, e.Name())
		}
	}
	return out
}

// claudeFolders are the folders in dir named after Claude. The data of other
// apps is not looked into: the system may ask the user to allow that.
func claudeFolders(dir string) []string {
	var out []string
	for _, name := range subfolders(dir) {
		if strings.Contains(strings.ToLower(name), "claude") {
			out = append(out, name)
		}
	}
	return out
}

// claudeOrigin names where a conversation in config folder dir comes from.
func claudeOrigin(dir string) string {
	if coworkFolder(dir) != "" {
		return ClaudeDesktop
	}
	return "~/" + filepath.Base(dir)
}

// coworkFolder is the folder of the Cowork session whose config folder is dir,
// or "" when dir is not one's.
func coworkFolder(dir string) string {
	session := filepath.Dir(dir)
	if filepath.Base(dir) != ".claude" || filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(session)))) != coworkSessions {
		return ""
	}
	return session
}

// claudeConfigDir is the config folder of <dir>/projects/<project>/<id>.jsonl.
func claudeConfigDir(transcript string) string {
	return filepath.Dir(filepath.Dir(filepath.Dir(transcript)))
}

// coworkRecord is what Desktop keeps about a Cowork session, beside its folder.
// The transcript has neither: its cwd is an empty folder of the sandbox.
type coworkRecord struct {
	CLI      string   `json:"cliSessionId"`
	Title    string   `json:"title"`
	Folders  []string `json:"userSelectedFolders"`
	Archived bool     `json:"isArchived"`
}

// cwd is the project the user gave the session, or "" for none.
func (r coworkRecord) cwd() string {
	if len(r.Folders) > 0 && filepath.IsAbs(r.Folders[0]) {
		return filepath.Clean(r.Folders[0])
	}
	return ""
}

// readCowork reads the record of the session a transcript is of; ok is false
// when the transcript is not one of Cowork.
func readCowork(transcript string) (r coworkRecord, ok bool) {
	session := coworkFolder(claudeConfigDir(transcript))
	if session == "" {
		return r, false
	}
	// The folder is named as the record, or by the first part of its ID.
	id := strings.TrimPrefix(filepath.Base(session), "local_")
	cli := strings.TrimSuffix(filepath.Base(transcript), ".jsonl")
	parent := filepath.Dir(session)
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		name, isRecord := strings.CutPrefix(strings.TrimSuffix(e.Name(), ".json"), "local_")
		if !isRecord || filepath.Ext(e.Name()) != ".json" || name != id && !strings.HasPrefix(name, id+"-") {
			continue
		}
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxCoworkRecord {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(parent, e.Name()))
		var found coworkRecord
		if err != nil || json.Unmarshal(raw, &found) != nil {
			continue
		}
		if r = found; found.CLI == cli {
			break
		}
	}
	r.Title = trimSpace(r.Title)
	return r, true
}
