package transcript

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"alma-herdr/core"
)

// OpenCode stores many sessions in one local database. Keep the session ID
// as the last path component so saved panes and discovery share one key.
type openCodeSource struct{}

func (openCodeSource) Agent() core.AgentKind { return core.AgentOpenCode }

var openCodeID = regexp.MustCompile("^ses_[A-Za-z0-9]+$")

func openCodePath(opts DiscoverOptions) string {
	data := os.Getenv("XDG_DATA_HOME")
	if opts.HomeDir != "" || !filepath.IsAbs(data) {
		data = filepath.Join(resolveHome(opts.HomeDir), ".local", "share")
	}
	return filepath.Join(data, "opencode", "opencode.db")
}

func openCodeDB(path string) (*sql.DB, error) {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=busy_timeout(200)"}
	return sql.Open("sqlite", u.String())
}

func (s openCodeSource) Discover(opts DiscoverOptions) ([]DiscoveredSession, error) {
	return s.sessions(opts, "")
}

func (s openCodeSource) FindTranscript(id, cwd string, opts DiscoverOptions) string {
	if !openCodeID.MatchString(id) {
		return ""
	}
	opts.Cwd = cwd
	opts.Since = time.Time{}
	list, _ := s.sessions(opts, id)
	if len(list) == 0 {
		return ""
	}
	return list[0].Path
}

func (s openCodeSource) sessions(opts DiscoverOptions, id string) ([]DiscoveredSession, error) {
	path := openCodePath(opts)
	if !pathExists(path) {
		return nil, nil
	}
	db, err := openCodeDB(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var list []DiscoveredSession
	seen := map[string]bool{}
	for _, table := range []string{"session_v2", "session"} {
		var exists bool
		if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name=?)", table).Scan(&exists); err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		query := "SELECT id,directory,coalesce(title,''),time_created,time_updated FROM " + table + " WHERE parent_id IS NULL AND time_archived IS NULL AND time_updated>=?"
		args := []any{opts.Since.UnixMilli()}
		if id != "" {
			query += " AND id=?"
			args = append(args, id)
		}
		query += " ORDER BY time_updated DESC,id DESC"
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		count := 0
		for rows.Next() {
			var d DiscoveredSession
			var created, updated int64
			if err := rows.Scan(&d.SessionID, &d.Cwd, &d.Title, &created, &updated); err != nil {
				rows.Close()
				return nil, err
			}
			if !openCodeID.MatchString(d.SessionID) || seen[d.SessionID] || opts.Cwd != "" && !sameCleanPath(opts.Cwd, d.Cwd) {
				continue
			}
			seen[d.SessionID] = true
			d.Agent = s.Agent()
			d.Path = filepath.Join(path, d.SessionID)
			d.StartedAt = time.UnixMilli(created)
			d.UpdatedAt = time.UnixMilli(updated)
			list = append(list, d)
			count++
			if opts.Limit > 0 && count >= opts.Limit {
				break
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	sortSessionsNewest(list)
	if opts.Limit > 0 && len(list) > opts.Limit {
		list = list[:opts.Limit]
	}
	return list, nil
}

// OpenCodeBusy checks the individual session. The server holds the shared
// database open even when every session is idle.
func OpenCodeBusy(path string) bool {
	db, err := openCodeDB(filepath.Dir(path))
	if err != nil {
		return false
	}
	defer db.Close()
	var busy bool
	err = db.QueryRow("SELECT coalesce(time_busy,0)>coalesce(time_idle,0) FROM session_v2 WHERE id=?", filepath.Base(path)).Scan(&busy)
	return err == nil && busy
}

// OpenCodeUpdated is when a session was last written to, or zero.
func OpenCodeUpdated(path string) time.Time {
	db, err := openCodeDB(filepath.Dir(path))
	if err != nil {
		return time.Time{}
	}
	defer db.Close()
	var newest int64
	for _, table := range []string{"session_v2", "session"} {
		var at int64
		if db.QueryRow("SELECT time_updated FROM "+table+" WHERE id=?", filepath.Base(path)).Scan(&at) == nil {
			newest = max(newest, at)
		}
	}
	if newest == 0 {
		return time.Time{}
	}
	return time.UnixMilli(newest)
}

type openCodeHistory struct {
	items    []core.ChatItem
	settings core.AgentSettings
	usage    turnUsage
	start    time.Time
	reply    int
}

func readOpenCode(path string) (*openCodeHistory, error) {
	id := filepath.Base(path)
	if !openCodeID.MatchString(id) {
		return nil, os.ErrInvalid
	}
	db, err := openCodeDB(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var v2, parts bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE name='session_v2'), EXISTS(SELECT 1 FROM sqlite_master WHERE name='session_part')").Scan(&v2, &parts); err != nil {
		return nil, err
	}
	h := &openCodeHistory{reply: -1}
	if v2 {
		err = tx.QueryRow("SELECT directory,coalesce(title,'') FROM session_v2 WHERE id=?", id).Scan(&h.settings.Cwd, &h.settings.Title)
		if errors.Is(err, sql.ErrNoRows) {
			v2 = false
		} else if err != nil {
			return nil, err
		}
	}
	messages := "SELECT id,type,data FROM session_message WHERE session_id=? ORDER BY seq"
	partQuery := "SELECT message_id,type,coalesce(call_id,''),data FROM session_part WHERE session_id=? ORDER BY message_id,ordinal"
	if !v2 {
		if err := tx.QueryRow("SELECT directory,coalesce(title,'') FROM session WHERE id=?", id).Scan(&h.settings.Cwd, &h.settings.Title); err != nil {
			return nil, err
		}
		messages = "SELECT id,'',data FROM message WHERE session_id=? ORDER BY time_created,id"
		partQuery = "SELECT message_id,'','',data FROM part WHERE session_id=? ORDER BY id"
	}
	byMessage := map[string][]any{}
	if parts || !v2 {
		rows, err := tx.Query(partQuery, id)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var mid, kind, call string
			var raw []byte
			if err := rows.Scan(&mid, &kind, &call, &raw); err != nil {
				return nil, err
			}
			var part map[string]any
			if json.Unmarshal(raw, &part) != nil || part == nil {
				continue
			}
			if kind != "" {
				part["type"] = kind
			}
			if call != "" {
				part["id"] = call
			}
			byMessage[mid] = append(byMessage[mid], part)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	rows, err := tx.Query(messages, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var mid, role string
		var raw []byte
		if err := rows.Scan(&mid, &role, &raw); err != nil {
			return nil, err
		}
		var data map[string]any
		if json.Unmarshal(raw, &data) != nil {
			continue
		}
		h.message(mid, firstNonEmpty(role, strField(data, "role")), data, byMessage[mid])
	}
	return h, rows.Err()
}
