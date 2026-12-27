package ui

import (
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

func sessionFilePath(cwd, path string) string {
	if !filepath.IsAbs(path) && cwd != "" {
		return filepath.Join(cwd, path)
	}
	return filepath.Clean(path)
}

func changedPaths(cwd string, files []changedFile) []string {
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = sessionFilePath(cwd, f.path)
	}
	return paths
}

// Use the shortest distinct suffix, even when two files share a parent name.
func fileLabels(paths []string) map[string]string {
	names := make(map[string]string, len(paths))
	for _, path := range paths {
		names[path] = filepath.Base(path)
	}
	for {
		count := make(map[string]int, len(names))
		for _, name := range names {
			count[name]++
		}
		changed := false
		for path, name := range names {
			if count[name] < 2 || name == path {
				continue
			}
			dir := strings.TrimSuffix(path, name)
			parent := strings.TrimSuffix(dir, string(filepath.Separator))
			names[path] = path[strings.LastIndexByte(parent, filepath.Separator)+1:]
			changed = true
		}
		if !changed {
			return names
		}
	}
}

type fileLink struct {
	path, hint, name string
}

var fileLineSuffix = regexp.MustCompile(":[0-9]+(?::[0-9]+)?$")

func localFileLink(cwd, dest string) (fileLink, bool) {
	dest = filepath.ToSlash(dest)
	if filepath.VolumeName(dest) != "" && !strings.HasPrefix(dest, "//") {
		dest = "/" + dest
	}
	u, err := url.Parse(dest)
	if err != nil || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.Path == "" || strings.HasSuffix(u.Path, "/") {
		return fileLink{}, false
	}
	if u.Scheme != "" && u.Scheme != "file" {
		return fileLink{}, false
	}
	if u.Host != "" && (u.Scheme != "file" || !strings.EqualFold(u.Host, "localhost")) {
		return fileLink{}, false
	}
	path := filepath.FromSlash(u.Path)
	if filepath.Separator == '\\' && strings.HasPrefix(path, "\\") && filepath.VolumeName(path[1:]) != "" {
		path = path[1:]
	}
	if strings.HasPrefix(filepath.ToSlash(path), "//") || strings.IndexFunc(path+u.Fragment, unicode.IsControl) >= 0 {
		return fileLink{}, false
	}
	if !filepath.IsAbs(path) {
		if !filepath.IsAbs(cwd) || u.Scheme != "" {
			return fileLink{}, false
		}
		path = filepath.Join(cwd, path)
	}
	path = filepath.Clean(path)
	link := fileLink{path: strings.TrimSuffix(path, fileLineSuffix.FindString(path)), hint: path}
	if u.Fragment != "" {
		link.hint += "#" + u.Fragment
	}
	return link, true
}

// Only link code spans that unambiguously name a file in this turn.
func changedReferences(cwd string, paths []string) map[string]string {
	refs := map[string]string{}
	for path, name := range fileLabels(paths) {
		if !filepath.IsAbs(path) {
			continue
		}
		refs[name], refs[path] = path, path
		if rel, err := filepath.Rel(cwd, path); err == nil && filepath.IsLocal(rel) && rel != filepath.Base(rel) {
			refs[rel] = path
		}
	}
	return refs
}

// Viva drops local destinations. Give them temporary link IDs for parsing,
// leaving literal code, images and web links intact.
var fileReference = regexp.MustCompile(`\x60+[^\x60]*\x60+|!?\[[^\]\n]*\]\((?:[^()\n]|\([^()\n]*\))+\)|https?://[^\s<>]+|file:///[^\s<>，。；、）]+`)

func prepareFileLinks(source, cwd string, changes []changedFile) (string, map[string]fileLink) {
	if !strings.Contains(source, "](") && !strings.Contains(source, "file:///") && len(changes) == 0 {
		return source, nil
	}
	prefix := "https://file.invalid/"
	for strings.Contains(source, prefix) {
		prefix += "_"
	}
	var fence markdownFence
	var out strings.Builder
	links := make(map[string]fileLink)
	paths := changedPaths(cwd, changes)
	refs := changedReferences(cwd, paths)
	for line := range strings.SplitAfterSeq(source, "\n") {
		if fence.code(line) {
			out.WriteString(line)
			continue
		}
		out.WriteString(fileReference.ReplaceAllStringFunc(line, func(ref string) string {
			var label, dest, tail string
			var link fileLink
			switch {
			case ref[0] == '`':
				path, ok := refs[filepath.FromSlash(strings.Trim(ref, "`"))]
				if !ok {
					return ref
				}
				link = fileLink{path: path, hint: path}
			case strings.HasPrefix(ref, "["):
				label, dest, _ = strings.Cut(ref[1:len(ref)-1], "](")
				dest, _, _ = strings.Cut(dest, ` "`)
				dest = strings.Trim(dest, "<>")
			case strings.HasPrefix(ref, "file:///"):
				dest = strings.TrimRight(ref, ".,;:!?)")
				tail = ref[len(dest):]
			default:
				return ref
			}
			if link.path == "" {
				var ok bool
				link, ok = localFileLink(cwd, dest)
				if !ok {
					return ref
				}
			}
			id := prefix + strconv.Itoa(len(links))
			links[id] = link
			paths = append(paths, link.path)
			if label == "" || label == dest || label == link.path || label == filepath.Base(link.path) || strings.HasPrefix(label, "file:///") {
				label = id
			}
			return "[" + label + "](" + id + ")" + tail
		}))
	}
	if len(links) == 0 {
		return source, nil
	}
	names := fileLabels(paths)
	for id, link := range links {
		link.name = names[link.path]
		links[id] = link
	}
	return out.String(), links
}
