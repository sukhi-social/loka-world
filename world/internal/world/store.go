// Package world は、部屋の記録と、毎回わたす world_context。
//
// docs/world-design.md の六つの約束を、ここで守る:
// 時刻と経過・しおり・出どころつきの記録・実績つきの見積もり・間をあけた想起・夜の片づけ。
package world

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"sync"
	"time"

	"loka/world/internal/clock"
	"loka/world/internal/room"
)

// SessionGap より長くあいたら、別の作業とみなす。
const SessionGap = 30 * time.Minute

// World は、ひとつの部屋。
type World struct {
	Clock clock.Clock
	Loc   *time.Location
	Room  *room.Box
	state *os.Root
	mu    sync.Mutex
}

// Open は、dataDir の下に room/ と state/ を用意する。
func Open(dataDir string, c clock.Clock, loc *time.Location) (*World, error) {
	r, err := room.Open(dataDir + "/room")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir+"/state", 0o700); err != nil {
		return nil, err
	}
	s, err := os.OpenRoot(dataDir + "/state")
	if err != nil {
		return nil, err
	}
	return &World{Clock: c, Loc: loc, Room: r, state: s}, nil
}

func (w *World) now() time.Time { return w.Clock.Now() }

// readJSON は、無ければ fallback のまま。
func (w *World) readJSON(name string, v any) error {
	b, err := w.state.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// writeJSON は、一時ファイルに書いてから入れ替える。ひとつ前の版は .bak に残す。
func (w *World) writeJSON(name string, v any, keepBak bool) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp := name + ".tmp"
	if err := w.state.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	if keepBak {
		if _, err := w.state.Stat(name); err == nil {
			_ = w.state.Remove(name + ".bak")
			if err := w.state.Rename(name, name+".bak"); err != nil {
				return err
			}
		}
	}
	return w.state.Rename(tmp, name)
}

func (w *World) appendJSONL(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := w.state.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func readJSONL[T any](w *World, name string) ([]T, error) {
	f, err := w.state.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []T
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		if len(sc.Bytes()) == 0 {
			continue
		}
		var v T
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, sc.Err()
}

func (w *World) local(t time.Time) string { return t.In(w.Loc).Format("2006-01-02 15:04") }

func humanize(d time.Duration) string { return clock.Humanize(d) }
