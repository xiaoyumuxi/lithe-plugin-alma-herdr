package transcript

// Codex packs a rollout nothing was written to for some twelve days:
// rollout-….jsonl becomes rollout-….jsonl.zst. It unpacks one in place when the
// session is resumed. Everywhere else a conversation goes by the name of the plain
// file, so that it stays the same one; what reads it falls back to the packed file
// here (server-go/internal/herdrtranscript/codexpacked.go, as of e474f2ce).

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	codexPacked = ".zst" // what Codex adds to a packed rollout's name
	// codexUnpackMost is the largest rollout unpacked to be looked into.
	codexUnpackMost = 2 << 30
	// codexUnpackedKept is how many unpacked ones are kept, and codexUnpackedFor
	// how long after they were last asked for.
	codexUnpackedKept = 6
	codexUnpackedFor  = 24 * time.Hour
)

var errCodexTooLarge = errors.New("this chat is too large to open")

// packedPath is the packed file of a rollout that has no plain one.
func packedPath(path string) (string, bool) {
	name := filepath.Base(path)
	if !strings.HasPrefix(name, "rollout-") || !strings.HasSuffix(name, ".jsonl") || pathExists(path) {
		return "", false
	}
	packed := path + codexPacked
	return packed, pathExists(packed)
}

// openTranscript opens a transcript, or a plain copy of a packed one.
func openTranscript(path string) (*os.File, error) {
	f, err := os.Open(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return f, err
	}
	packed, ok := packedPath(path)
	if !ok {
		return f, err
	}
	return openUnpacked(packed, codexUnpackedDir())
}

// codexUnpackedDir is where rollouts are unpacked to be looked into: a folder of
// this user's own, as they hold conversations.
var codexUnpackedDir = sync.OnceValue(func() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "alma-herdr", "codex-history")
})

func codexUnpacker(r io.Reader) (*zstd.Decoder, error) {
	return zstd.NewReader(r, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(128<<20))
}

// readPacked gives what a packed file holds to read.
func readPacked(file string, read func(io.Reader) error) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := codexUnpacker(f)
	if err != nil {
		return err
	}
	defer z.Close()
	return read(z)
}

// packedHead is the first most bytes a packed file holds, and packedTail the last;
// whole tells that these are all of them. Neither writes a copy: the list of
// conversations asks this of every file.
func packedHead(file string, most int64) (buf []byte, whole bool, err error) {
	err = readPacked(file, func(r io.Reader) (err error) {
		buf, err = io.ReadAll(io.LimitReader(r, most+1))
		return err
	})
	if int64(len(buf)) > most {
		return buf[:most], false, err
	}
	return buf, true, err
}

func packedTail(file string, most int64) (buf []byte, whole bool, err error) {
	whole = true
	err = readPacked(file, func(r io.Reader) error {
		part := make([]byte, 256<<10)
		for {
			n, err := r.Read(part)
			buf = append(buf, part[:n]...)
			if int64(len(buf)) > 2*most+int64(len(part)) {
				buf, whole = append(buf[:0], buf[int64(len(buf))-most:]...), false
			}
			if err != nil {
				if err == io.EOF {
					err = nil
				}
				return err
			}
		}
	})
	if int64(len(buf)) > most {
		buf, whole = buf[int64(len(buf))-most:], false
	}
	return buf, whole, err
}

var codexUnpacking sync.Mutex

// openUnpacked opens a plain copy in dir of the packed rollout file, which is made
// when it isn't there yet. Codex's own files are left as they are.
func openUnpacked(file, dir string) (*os.File, error) {
	if dir == "" {
		return nil, errors.New("no folder to unpack the chat in")
	}
	st, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	codexUnpacking.Lock()
	defer codexUnpacking.Unlock()
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%d", file, st.Size(), st.ModTime().UnixNano()))
	own := filepath.Join(dir, hex.EncodeToString(sum[:8]))
	out := filepath.Join(own, strings.TrimSuffix(filepath.Base(file), codexPacked))
	if !pathExists(out) {
		if err := os.MkdirAll(own, 0o700); err != nil {
			return nil, err
		}
		if err := unpackCodexTo(file, out); err != nil {
			_ = os.RemoveAll(own)
			return nil, err
		}
	}
	now := time.Now()
	_ = os.Chtimes(own, now, now)
	f, err := os.Open(out)
	tidyCodexUnpacked(dir, now)
	return f, err
}

func unpackCodexTo(file, out string) error {
	return readPacked(file, func(r io.Reader) error {
		tmp := out + "." + strconv.Itoa(os.Getpid()) + ".tmp"
		f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		n, err := io.Copy(f, io.LimitReader(r, codexUnpackMost+1))
		if err == nil && n > codexUnpackMost {
			err = errCodexTooLarge
		}
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
		return os.Rename(tmp, out)
	})
}

// tidyCodexUnpacked removes the copies nobody asked for lately.
func tidyCodexUnpacked(dir string, now time.Time) {
	type copied struct {
		path string
		used time.Time
	}
	var all []copied
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && e.IsDir() {
			all = append(all, copied{filepath.Join(dir, e.Name()), fi.ModTime()})
		}
	}
	slices.SortFunc(all, func(a, b copied) int {
		return cmp.Or(b.used.Compare(a.used), cmp.Compare(a.path, b.path))
	})
	for i, c := range all {
		if i >= codexUnpackedKept || now.Sub(c.used) > codexUnpackedFor {
			_ = os.RemoveAll(c.path)
		}
	}
}
