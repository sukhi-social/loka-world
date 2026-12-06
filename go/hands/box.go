package main

// 箱。root の下だけを見るファイルシステム。hako の作法の、Go での形:
//   - os.Root が、symlink も .. も、外へ出る道を断る
//   - 消さない。上書きも、前のものを .trash/ へ移す
//   - .trash/ と .log/ は、見せない・触らせない

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Box is the rooted filesystem all tools work inside.
type Box struct {
	root *os.Root
	dir  string
	mu   sync.Mutex
}

func OpenBox(dir string) (*Box, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Box{root: root, dir: dir}, nil
}

// Write puts text at rel, moving any previous file to .trash/ first. 消さない。
// 戻りは、置いた場所と、前のものの行き先(無ければ空)。約束は、表から確かめられる形で。
func (b *Box) Write(rel, text string, now time.Time) (string, string, error) {
	rel = path.Clean("/" + rel)[1:]
	if rel == "" || strings.HasPrefix(rel, ".trash") || strings.HasPrefix(rel, ".log") {
		return "", "", fmt.Errorf(".trash は、そっと置けない(.trash/ と .log/ は、見せない・触らせない)")
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".trash" || seg == ".log" {
			return "", "", fmt.Errorf(".trash は、そっと置けない(移される場所であって、置く場所ではない)")
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	dir := path.Dir(rel)
	if dir != "." {
		if err := b.root.MkdirAll(dir, 0o700); err != nil {
			return "", "", err
		}
	}
	prev := ""
	if _, err := b.root.Stat(rel); err == nil {
		// 前のものを、trash へ。上書きは、消すことの言い換えではない。
		trashDir := path.Join(".trash", path.Dir(rel))
		_ = b.root.MkdirAll(trashDir, 0o700)
		stamp := now.Format("20060102-150405.000000000")
		dst := path.Join(trashDir, fmt.Sprintf("%s.%s", path.Base(rel), stamp))
		if err := b.root.Rename(rel, dst); err != nil {
			return "", "", fmt.Errorf("前のものを .trash へ移せなかった: %w", err)
		}
		prev = dst
	}
	f, err := b.root.Create(rel)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		return "", "", err
	}
	return rel, prev, nil
}

// Read returns the file's content, or an honest absence.
func (b *Box) Read(rel string) (string, error) {
	rel = path.Clean("/" + rel)[1:]
	b.mu.Lock()
	defer b.mu.Unlock()
	data, err := b.root.ReadFile(rel)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil // 無い。あることと、無いことを、混ぜない
		}
		return "", err
	}
	return string(data), nil
}

// Tree lists dir to depth 2, skipping .trash and .log (hako の作法:見せない)。
func (b *Box) Tree(rel string, depth int) ([]string, error) {
	rel = path.Clean("/" + rel)[1:]
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, err := b.root.Stat(rel); err != nil {
		// 机が、まだ無い。それは、失敗ではなく、はじまり。正直に、無いと言う。
		return nil, nil
	}
	var out []string
	var walk func(p string, d int) error
	walk = func(p string, d int) error {
		if d > depth {
			return nil
		}
		entries, err := fs.ReadDir(b.root.FS(), p)
		if err != nil {
			return err
		}
		for _, e := range entries {
			name := e.Name()
			if name == ".trash" || name == ".log" {
				continue
			}
			child := path.Join(p, name)
			suffix := ""
			if e.IsDir() {
				suffix = "/"
			}
			out = append(out, child+suffix)
			if e.IsDir() {
				if err := walk(child, d+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(rel, 1); err != nil {
		return nil, err
	}
	return out, nil
}

// ── タスク(state/tasks.json)───────────────────────────────────────

type Task struct {
	ID      int    `json:"id"`
	Content string `json:"content"`
	Done    bool   `json:"done"`
	Created string `json:"created_at"`
	Updated string `json:"updated_at,omitempty"`
}

func (b *Box) LoadTasks() []Task {
	b.mu.Lock()
	defer b.mu.Unlock()
	data, err := b.root.ReadFile("state/tasks.json")
	if err != nil {
		return nil
	}
	var tasks []Task
	_ = json.Unmarshal(data, &tasks)
	return tasks
}

func (b *Box) SaveTasks(tasks []Task) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.root.MkdirAll("state", 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(tasks, "", " ")
	if err != nil {
		return err
	}
	f, err := b.root.Create("state/tasks.json")
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(data)
	return err
}

// ── 小さな手 ────────────────────────────────────────────────────────

func textResult(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func today() string { return time.Now().Format("2006-01-02") }

func now2() string { return time.Now().Format(time.RFC3339) }

func mathRound1(f float64) float64 { return math.Round(f*10) / 10 }

func jsonMarshal(v any) ([]byte, error)   { return json.Marshal(v) }
func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// strictUnmarshal は、知らない鍵を黙って無視しない。
// when の打ち間違い(equals と eq の取り違えなど)は、無言の skipped になるより、断りの一文のほうが親切。
func strictUnmarshal(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
