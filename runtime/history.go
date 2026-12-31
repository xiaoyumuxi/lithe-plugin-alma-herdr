package runtime

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"alma-herdr/core"
	"alma-herdr/hc"
)

// History controls visibility. Transcripts stay in the runtime, and so do the
// driver and pending messages while a CLI that was put away finishes its turn;
// see endUnused.
const (
	archived = "archived"
	removed  = "removed"
)

type historyEntry struct {
	key   string
	state string
}

// The runtime ID can be reused after a restart and can change on discovery.
// Namespace the CLI identity by project and agent, never by display title.
func historyKey(s core.Session, fallback string) string {
	identity := fallback
	if s.SessionID != "" {
		identity = "session:" + s.SessionID
	} else if s.TranscriptPath != "" {
		identity = "path:" + filepath.Clean(s.TranscriptPath)
	}
	if identity == "" {
		return ""
	}
	project := s.WorkspaceID
	if s.Cwd != "" {
		project = filepath.Clean(s.Cwd)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(project+"\x00"+string(s.Agent)+"\x00"+identity)))
}

func (b *LiveBackend) historyFile(key string) (string, error) { return b.markFile("history-v1", key) }

// markFile is the file in folder that has what is kept about a conversation.
func (b *LiveBackend) markFile(folder, key string) (string, error) {
	home := b.cfg.DiscoverOptions.HomeDir
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(home, ".alma", "herdr", folder, key), nil
}

// One atomic marker per conversation: saving in one project cannot overwrite
// another window's changes. Only Alma's own marker is removed on unarchive.
func (b *LiveBackend) saveHistory(key, state string) error {
	path, err := b.historyFile(key)
	if err != nil {
		return err
	}
	if state == "" {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return writeMark(path, state)
}

func writeMark(path, content string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".mark-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(content)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

// A persistent terminal can be restored before its CLI creates a transcript.
// Include creation time because addresses can be reused by a new daemon.
func terminalIdentity(r hc.Record) string {
	return fmt.Sprintf("terminal:%s:%d", r.Address, r.CreatedMS)
}

// Called under b.mu when a session becomes known or acquires a CLI identity.
// For a local CLI with no identity yet, the mark lives on the session until
// discovery can persist it. Never write a mark against e.g. "pi-new-1".
func (b *LiveBackend) syncHistory(st *sessionState, fallback string) error {
	key := historyKey(st.session, fallback)
	if key == "" || st.history.key == key {
		return nil
	}
	path, err := b.historyFile(key)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	state := string(data)
	if state == "" && st.history.state != "" {
		state = st.history.state
		if err := b.saveHistory(key, state); err != nil {
			return err
		}
	}
	old := st.history.key
	st.history = historyEntry{key: key, state: state}
	b.syncResume(st, old)
	b.takeChoice(st)
	return nil
}

func (b *LiveBackend) SetArchived(id string, archive bool) error {
	if archive {
		return b.changeHistory(id, archived)
	}
	return b.changeHistory(id, "")
}

// DeleteSession hides a conversation. A plain terminal has no transcript to
// hide, so removing it ends its process, including when held by the daemon.
func (b *LiveBackend) DeleteSession(id string) error {
	b.mu.Lock()
	st := b.sessions[id]
	if st == nil || st.session.Agent != core.AgentShell {
		b.mu.Unlock()
		return b.changeHistory(id, removed)
	}
	if st.session.Connecting || st.driver == nil || st.history.state == removed {
		b.mu.Unlock()
		return ErrTurnRunning
	}
	st.history.state = removed
	driver := st.driver
	b.mu.Unlock()

	var err error
	if b.held != nil {
		err = driver.Close()
	} else {
		err = b.ptyMgr.Stop(id)
	}
	b.mu.Lock()
	if err == nil {
		delete(b.sessions, id)
	} else {
		st.history.state = ""
	}
	b.mu.Unlock()
	b.emit(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
	return err
}

// endRetry is the pause after a CLI could not be ended.
const endRetry = 30 * time.Second

// resumable reports whether the conversation can go on without its CLI: it has a
// transcript, or nothing was said.
func (st *sessionState) resumable() bool {
	l := &st.live
	return st.session.SessionID != "" && st.session.TranscriptPath != "" ||
		!l.delivered && len(l.echoes) == 0 && len(st.items) == 0
}

// canEnd reports whether the CLI can be ended without losing anything. b.mu is
// held.
func (st *sessionState) canEnd(now time.Time) bool {
	s, l := st.session, &st.live
	if st.driver == nil || !st.driver.Alive() || s.Connecting ||
		l.ending || l.delivering || len(l.outbox) > 0 || now.Before(l.endAgainAt) {
		return false
	}
	if !st.resumable() {
		return false
	}
	if s.Status == core.StatusBlocked {
		return st.history.state != "" // nobody is going to answer it
	}
	return !l.settledAt.IsZero() && now.Sub(l.settledAt) >= replyGrace
}

func (b *LiveBackend) changeHistory(id, state string) error {
	b.mu.RLock()
	st := b.sessions[id]
	if st == nil || st.history.state == removed {
		b.mu.RUnlock()
		return ErrSessionNotFound
	}
	term, held := st.driver.(*hc.Terminal)
	unbound := st.history.key == "" && st.session.SessionID == "" && st.session.TranscriptPath == ""
	b.mu.RUnlock()

	var fallback string
	if held && unbound {
		records, err := b.held.List(context.Background(), map[string]string{"app": owner})
		if err != nil {
			return err
		}
		for _, r := range records {
			if r.Address == term.Address() {
				fallback = terminalIdentity(r)
				break
			}
		}
		if fallback == "" {
			return ErrSessionNotFound
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sessions[id] != st || st.history.state == removed {
		return ErrSessionNotFound
	}
	if err := b.syncHistory(st, fallback); err != nil {
		return err
	}
	if st.history.key != "" {
		if err := b.saveHistory(st.history.key, state); err != nil {
			return err
		}
	}
	st.history.state = state
	return nil
}
