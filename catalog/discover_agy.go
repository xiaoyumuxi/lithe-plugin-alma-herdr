package catalog

// The plugins of Antigravity CLI and the skills they bring
// (server-go/internal/herdr/commands.go, as of 2ec85506).

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// agyPlugin is an Antigravity CLI plugin's folder, the name its skills are
// typed under, and any manifest-declared skill paths.
type agyPlugin struct {
	dir, name string
	skills    []string
	hasSkills bool
}

// agyPlugins lists enabled Antigravity CLI plugins under <config>/plugins.
// Enablement follows agy's precedence: config.json's plugins[dirName].enabled
// overrides the plugin manifest's disabled flag (default enabled).
func agyPlugins(config string) []agyPlugin {
	pluginsDir := filepath.Join(config, "plugins")
	var cfg struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	if cb, err := os.ReadFile(filepath.Join(config, "config.json")); err == nil {
		_ = json.Unmarshal(cb, &cfg)
	}
	var out []agyPlugin
	for _, e := range listCommandDir(pluginsDir) {
		dirName := e.Name()
		if strings.HasPrefix(dirName, ".") || !entryIsDir(pluginsDir, e) {
			continue
		}
		dir := filepath.Join(pluginsDir, dirName)
		var manifest struct {
			Name     any             `json:"name"`
			Disabled any             `json:"disabled"`
			Skills   json.RawMessage `json:"skills"`
		}
		for _, sub := range []string{"", ".antigravity-plugin", ".gemini-plugin", ".claude-plugin"} {
			if mb, err := os.ReadFile(filepath.Join(dir, sub, "plugin.json")); err == nil {
				_ = json.Unmarshal(mb, &manifest)
				break
			}
		}
		enabled := manifest.Disabled != true
		if raw, ok := cfg.Plugins[dirName]; ok {
			var state struct {
				Enabled *bool `json:"enabled"`
			}
			if json.Unmarshal(raw, &state) == nil && state.Enabled != nil {
				enabled = *state.Enabled
			}
		}
		name := dirName
		if n, ok := manifest.Name.(string); ok && pluginName.MatchString(n) {
			name = n
		}
		if !enabled || !pluginName.MatchString(name) {
			continue
		}
		pl := agyPlugin{dir: dir, name: name}
		if raw := bytes.TrimSpace(manifest.Skills); len(raw) > 0 && string(raw) != "null" {
			var one string
			var many []any
			switch {
			case json.Unmarshal(raw, &one) == nil:
				pl.hasSkills = true
				if one != "" {
					pl.skills = []string{one}
				}
			case json.Unmarshal(raw, &many) == nil:
				pl.hasSkills = true
				for _, v := range many {
					if s, ok := v.(string); ok && s != "" {
						pl.skills = append(pl.skills, s)
					}
				}
			}
		}
		out = append(out, pl)
	}
	return out
}

// agyPluginSkills discovers a plugin's skills from either its manifest-declared
// paths (strictly within the plugin root) or the default <pluginDir>/skills.
func agyPluginSkills(pl agyPlugin) []namedFile {
	if !pl.hasSkills {
		return skillDirs(filepath.Join(pl.dir, "skills"))
	}
	realRoot, err := filepath.EvalSymlinks(pl.dir)
	if err != nil {
		realRoot = pl.dir
	}
	var out []namedFile
	for _, raw := range pl.skills {
		if filepath.IsAbs(raw) || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, `\`) {
			continue
		}
		target := filepath.Join(pl.dir, filepath.FromSlash(raw))
		if !pathWithin(target, pl.dir) {
			continue
		}
		realTarget, err := filepath.EvalSymlinks(target)
		if err != nil || !pathWithin(realTarget, realRoot) {
			continue
		}
		if st, err := os.Stat(realTarget); err != nil || !st.IsDir() {
			continue
		}
		f := filepath.Join(target, "SKILL.md")
		if st, err := os.Stat(f); err == nil && !st.IsDir() {
			if name := filepath.Base(target); utf8.ValidString(name) {
				out = append(out, namedFile{name, f})
			}
			continue
		}
		out = append(out, skillDirs(target)...)
	}
	return out
}
