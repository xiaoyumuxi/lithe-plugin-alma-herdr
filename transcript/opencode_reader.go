package transcript

import (
	"os"
	"path/filepath"
	"reflect"
)

// SQLite updates parts in place. The tail cursor counts changed snapshots,
// while the paging cursor is an item index in the current snapshot.
type openCodeReader struct {
	history *openCodeHistory
	stamp   [2]fileStamp
}

type fileStamp struct{ size, modified int64 }

func (r *Reader) openCodeHistory() (*openCodeHistory, error) {
	if r.oc.history != nil {
		return r.oc.history, nil
	}
	return readOpenCode(r.path)
}

func (h *openCodeHistory) before(end int64, want int) *Page {
	if end < 0 || end > int64(len(h.items)) {
		end = int64(len(h.items))
	}
	if want <= 0 {
		want = 40
	}
	start := max(0, end-int64(want))
	return &Page{Items: h.items[start:end], Start: start, End: end, HasMore: start > 0}
}

func (r *Reader) refreshOpenCode(want int, initial bool) (*Page, error) {
	path := filepath.Dir(r.path)
	var stamp [2]fileStamp
	for i, name := range []string{path, path + "-wal"} {
		if file, err := os.Stat(name); err == nil {
			stamp[i] = fileStamp{file.Size(), file.ModTime().UnixNano()}
		} else if i == 0 || !os.IsNotExist(err) {
			return nil, err
		}
	}
	prev := r.oc.history
	if !initial && prev != nil && stamp == r.oc.stamp {
		return &Page{}, nil
	}
	h, err := readOpenCode(r.path)
	if err != nil {
		return nil, err
	}
	r.oc.stamp = stamp
	// Other conversations share the WAL. Don't wake the UI on unrelated writes.
	if !initial && prev != nil && reflect.DeepEqual(prev.items, h.items) && reflect.DeepEqual(prev.settings, h.settings) {
		return &Page{}, nil
	}
	r.oc.history = h
	r.offset++
	if !initial && prev != nil {
		// Keep the first visible item when a new part arrives or a turn is undone.
		start := min(max(0, int(r.oldestOffset)), len(h.items))
		if start > 0 && start < len(prev.items) {
			for i, item := range h.items {
				if item.ID == prev.items[start].ID {
					start = i
					break
				}
			}
		}
		want = len(h.items) - start
	}
	page := h.before(-1, want)
	page.Replace = !initial
	r.oldestOffset = page.Start
	return page, nil
}
