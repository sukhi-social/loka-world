// Package room は、住人の部屋。root の下しか通らない箱(os.Root)。
//
// 作法(いまの部屋から持ってきたもの):
//   - 道は root の下だけ。os.Root が、symlink も .. も断る
//   - 消さない。上書きも移動の衝突も、前のものを .trash/ へ移す
//   - .trash/ は、見せない・触らせない
//   - 断るときは、次の一手を名指す
package room

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

// Areas は、部屋の場所(PARA)。
var Areas = []string{"desk", "library", "achievements", "shared_drive"}

// writable は、desk の手で書ける場所。shared_drive へ置くのは「出す」こと(L5)なので、
// 二段の門を通る Share だけが置ける。
var writable = map[string]bool{"desk": true, "library": true, "achievements": true}

// ReadLimit は、一度に読む上限。長いファイルは、打ち切ったと伝える。
const ReadLimit = 64 * 1024

type Box struct {
	root *os.Root
	mu   sync.Mutex
}

func Open(dir string) (*Box, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	for _, a := range Areas {
		if err := r.MkdirAll(a, 0o700); err != nil {
			return nil, err
		}
	}
	return &Box{root: r}, nil
}

func (b *Box) Close() error { return b.root.Close() }

// clean は、道を部屋の中の相対の形にそろえ、場所と .trash を確かめる。
func clean(p string) (string, error) {
	rel := strings.TrimPrefix(path.Clean("/"+strings.TrimSpace(p)), "/")
	if rel == "" {
		return "", nil
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".trash" {
			return "", errors.New(".trash/ は、移される場所であって、開く場所ではない")
		}
	}
	area := strings.SplitN(rel, "/", 2)[0]
	ok := false
	for _, a := range Areas {
		ok = ok || a == area
	}
	if !ok {
		return "", fmt.Errorf("%q は部屋の外。道は %s のどれかから始める(例: desk/kakeibo/plan.md)", p, strings.Join(Areas, "・"))
	}
	return rel, nil
}

func cleanWritable(p string) (string, error) {
	rel, err := clean(p)
	if err != nil {
		return "", err
	}
	area := strings.SplitN(rel, "/", 2)[0]
	if rel == area {
		return "", fmt.Errorf("%q は場所そのもの。中のファイルの道を書く(例: %s/notes.md)", p, area)
	}
	if !writable[area] {
		return "", fmt.Errorf("%s へ置くのは「出す」こと。desk の手では書けない。desk か achievements に置いてから、share の draft で二段の門を通す", area)
	}
	return rel, nil
}

// Entry は、木の一枚。
type Entry struct {
	Path string `json:"path"`
	Dir  bool   `json:"dir,omitempty"`
	Size int64  `json:"size,omitempty"`
}

// Tree は、p の下を depth 段まで並べる。p が空なら部屋全体。
func (b *Box) Tree(p string, depth int) ([]Entry, error) {
	rel, err := clean(p)
	if err != nil {
		return nil, err
	}
	if depth <= 0 {
		depth = 2
	}
	start := rel
	if start == "" {
		start = "."
	}
	var out []Entry
	base := strings.Count(start, "/")
	err = fs.WalkDir(b.root.FS(), start, func(fp string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if fp == start {
			return nil
		}
		if d.Name() == ".trash" {
			return fs.SkipDir
		}
		level := strings.Count(fp, "/") - base
		if start == "." {
			level = strings.Count(fp, "/") + 1
		}
		if level > depth {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		e := Entry{Path: fp, Dir: d.IsDir()}
		if !d.IsDir() {
			if info, err := d.Info(); err == nil {
				e.Size = info.Size()
			}
		}
		out = append(out, e)
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%q は無い。desk の tree で、いまある道を見る", p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, err
}

// Read は、ファイルを読む。ReadLimit を越えたら、そこで打ち切って truncated を返す。
func (b *Box) Read(p string) (text string, truncated bool, err error) {
	rel, err := clean(p)
	if err != nil {
		return "", false, err
	}
	f, err := b.root.Open(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, fmt.Errorf("%q は無い。desk の tree で、いまある道を見る", p)
	}
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, ReadLimit+1))
	if err != nil {
		return "", false, err
	}
	if len(buf) > ReadLimit {
		return string(buf[:ReadLimit]), true, nil
	}
	return string(buf), false, nil
}

// toTrash は、rel を .trash/ へ移し、その行き先を返す。b.mu を持って呼ぶ。
func (b *Box) toTrash(rel string, now time.Time) (string, error) {
	dir := path.Join(".trash", path.Dir(rel))
	if err := b.root.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	dst := path.Join(dir, fmt.Sprintf("%s.%s", path.Base(rel), now.UTC().Format("20060102-150405.000000000")))
	if err := b.root.Rename(rel, dst); err != nil {
		return "", fmt.Errorf("前のものを .trash へ移せなかった: %w", err)
	}
	return dst, nil
}

// Write は、text を p に置く。前のものがあれば .trash/ へ移す。戻りは、前のものの行き先(無ければ空)。
func (b *Box) Write(p, text string, now time.Time) (string, error) {
	rel, err := cleanWritable(p)
	if err != nil {
		return "", err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if d := path.Dir(rel); d != "." {
		if err := b.root.MkdirAll(d, 0o700); err != nil {
			return "", err
		}
	}
	prev := ""
	if info, err := b.root.Stat(rel); err == nil {
		if info.IsDir() {
			return "", fmt.Errorf("%q はフォルダー。中のファイルの道を書く", p)
		}
		if prev, err = b.toTrash(rel, now); err != nil {
			return "", err
		}
	}
	f, err := b.root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return "", err
	}
	return prev, f.Close()
}

// Move は、from を to へ移す。to が既にあれば断る(上書きしたいなら、先に write)。
func (b *Box) Move(from, to string) error {
	src, err := cleanWritable(from)
	if err != nil {
		return err
	}
	dst, err := cleanWritable(to)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, err := b.root.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%q は無い。desk の tree で、いまある道を見る", from)
	}
	if _, err := b.root.Stat(dst); err == nil {
		return fmt.Errorf("%q にはもう何かある。別の名前にするか、先にそちらを移す", to)
	}
	if d := path.Dir(dst); d != "." {
		if err := b.root.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	return b.root.Rename(src, dst)
}

// ShareLimit は、共有に出せるファイルの大きさの上限。鍵の形を、中身ぜんぶで確かめるため。
const ShareLimit = 8 * 1024 * 1024

// ShareSource は、共有に出すファイルを確かめ、行き先(shared_drive/…)と中身を返す。何も動かさない。
// 行き先は、場所の名前を shared_drive に替えた道(desk/kakeibo/a.md → shared_drive/kakeibo/a.md)。
func (b *Box) ShareSource(p string) (src, dst string, content []byte, err error) {
	src, err = cleanWritable(p)
	if err != nil {
		return "", "", nil, err
	}
	info, err := b.root.Stat(src)
	if errors.Is(err, fs.ErrNotExist) {
		return "", "", nil, fmt.Errorf("%q は無い。desk の tree で、いまある道を見る", p)
	}
	if err != nil {
		return "", "", nil, err
	}
	if info.IsDir() {
		return "", "", nil, fmt.Errorf("%q はフォルダー。共有に出すのは、ファイルを一つずつ", p)
	}
	if info.Size() > ShareLimit {
		return "", "", nil, fmt.Errorf("%q は大きすぎる(%d バイト)。8MiB までのファイルにする", p, info.Size())
	}
	content, err = b.root.ReadFile(src)
	if err != nil {
		return "", "", nil, err
	}
	dst = "shared_drive/" + strings.SplitN(src, "/", 2)[1]
	if _, err := b.root.Stat(dst); err == nil {
		return "", "", nil, fmt.Errorf("%q にはもう何かある。出すものの名前を変えてから、下書きからやりなおす", dst)
	}
	return src, dst, content, nil
}

// Share は、二段の門を通ったあとで、src を shared_drive へ移す。
func (b *Box) Share(p string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	src, dst, _, err := b.ShareSource(p)
	if err != nil {
		return "", err
	}
	if d := path.Dir(dst); d != "." {
		if err := b.root.MkdirAll(d, 0o700); err != nil {
			return "", err
		}
	}
	return dst, b.root.Rename(src, dst)
}

// IsDir は、p がフォルダーかどうか。無ければ、次の一手つきで断る。
func (b *Box) IsDir(p string) (bool, error) {
	rel, err := clean(p)
	if err != nil {
		return false, err
	}
	if rel == "" {
		return true, nil
	}
	info, err := b.root.Stat(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("%q は無い", p)
	}
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}

// MaxAppend は、追記で育てていい、ファイルの大きさ。読む上限(ReadLimit)に収まるようにする。
const MaxAppend = 48 * 1024

// Append は、p の終わりに text を足す(無ければ作る)。前のものは消えないので、.trash へは移さない。
// 何人もが同じ場所へ書くので、書き直しではなく足すだけにしてある。大きくなりすぎたら断る。
func (b *Box) Append(p, text string) error {
	rel, err := cleanWritable(p)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if d := path.Dir(rel); d != "." {
		if err := b.root.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	f, err := b.root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("%q はフォルダー。中のファイルの道を書く", p)
	}
	if info.Size()+int64(len(text)) > MaxAppend {
		return fmt.Errorf("%q は %d KiB に近い。いっぱいなので、library/ へ move して、あたらしく始める", p, MaxAppend/1024)
	}
	_, err = f.WriteString(text)
	return err
}

// Change は、since より後に書き換わったファイル。
type Change struct {
	Path string    `json:"path"`
	At   time.Time `json:"at"`
	Size int64     `json:"size"`
}

// Changed は、p の下で since より後に書き換わったファイルを、新しい順に最大 limit 件返す。
func (b *Box) Changed(p string, since time.Time, limit int) ([]Change, error) {
	rel, err := clean(p)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	start := rel
	if start == "" {
		start = "."
	}
	var out []Change
	err = fs.WalkDir(b.root.FS(), start, func(fp string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".trash" {
			return fs.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.ModTime().After(since) {
			out = append(out, Change{Path: fp, At: info.ModTime(), Size: info.Size()})
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, err
}
