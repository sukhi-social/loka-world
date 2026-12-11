// Package movein は、前の部屋(node/ と ruby/ の世界)から、新しい部屋へ、
// ひとりの住人の持ち物を運ぶ。
//
// 約束:
//   - 前の部屋は読むだけ。どのファイルも、書かない・動かさない・消さない
//   - 運び先は、空か、まだ無い場所だけ。前の部屋の中や、前の部屋を含む場所には運ばない
//   - 鍵・合言葉・トークンは運ばない。新しい部屋で作り直す
//   - 運ばなかったものは、理由を添えて報告に残す。黙って落とさない
//   - dry-run では、何も書かずに、何を運ぶかだけを返す
package movein

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Plan は、ひとつの引っ越し。
type Plan struct {
	Src     string // 前の部屋の WORLD_DATA(room/ と state/ を持つ)
	Dst     string // 新しい部屋の WORLD_DATA(空か、まだ無い)
	Account string // 運ぶ住人
	DryRun  bool
	Now     func() time.Time
}

type Moved struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Bytes int64  `json:"bytes"`
}

type Skip struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

type Report struct {
	At            time.Time         `json:"at"`
	Account       string            `json:"account"`
	DryRun        bool              `json:"dry_run"`
	Files         []Moved           `json:"files"`
	Bytes         int64             `json:"bytes"`
	Diary         int               `json:"diary"`
	Tasks         int               `json:"tasks"`
	TasksDone     int               `json:"tasks_done"`
	TaskIDs       map[string]string `json:"task_ids,omitempty"` // 前の id → 新しい id
	Skipped       []Skip            `json:"skipped,omitempty"`
	OtherAccounts []string          `json:"other_accounts,omitempty"`
}

// ReportFile は、運び先に置く報告の名前(state/ の下)。
const ReportFile = "moved-in.json"

var areas = []string{"desk", "library", "achievements", "shared_drive"}

// secrets は、前の部屋の state/ の直下にある、運ばないもの。
var secrets = map[string]string{
	"auth.json":         "鍵は運ばない。新しい部屋で作り直す",
	"passphrase":        "合言葉は運ばない。新しい部屋では WORLD_PASSPHRASE で渡す",
	"oauth_client.json": "鍵は運ばない。新しい部屋で作り直す",
	"sukhi_app.json":    "sukhi への登録は、新しい部屋がはじめのサインインで作り直す",
	"github_token":      "トークンは運ばない",
}

func Run(p Plan) (Report, error) {
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	rep := Report{At: now(), Account: p.Account, DryRun: p.DryRun, TaskIDs: map[string]string{}}
	if err := validAccount(p.Account); err != nil {
		return rep, err
	}
	src, dst, err := checkPlaces(p.Src, p.Dst)
	if err != nil {
		return rep, err
	}
	root, err := os.OpenRoot(src)
	if err != nil {
		return rep, err
	}
	defer root.Close()
	old := root.FS()

	userRoom := path.Join("room", "users", p.Account)
	userState := path.Join("state", "users", p.Account)
	if !isDir(old, userRoom) && !isDir(old, userState) {
		return rep, fmt.Errorf("前の部屋に %s の持ち物が見つからない(%s も %s も無い)", p.Account, userRoom, userState)
	}

	var copies []copyJob

	// 部屋の四つの場所は、そのまま。
	for _, a := range areas {
		if err := collect(old, path.Join(userRoom, a), path.Join("room", a), &copies, &rep); err != nil {
			return rep, err
		}
	}
	// 日記は、書庫の diary/ へ。公開の日記も、まずは書庫に置く(出すのは住人が決める)。
	for _, vis := range []string{"public", "private"} {
		n := len(copies)
		if err := collect(old, path.Join(userRoom, "diary", vis), path.Join("room", "library", "diary", vis), &copies, &rep); err != nil {
			return rep, err
		}
		rep.Diary += len(copies) - n
	}
	// 部屋のほかのもの。
	if ents, err := fs.ReadDir(old, userRoom); err == nil {
		for _, e := range ents {
			if e.Name() == "diary" || contains(areas, e.Name()) {
				continue
			}
			rep.Skipped = append(rep.Skipped, Skip{Path: path.Join(userRoom, e.Name()), Why: "新しい部屋に同じ場所が無い。前の部屋に残してある"})
		}
	}
	// ほかの住人とチーム。
	if ents, err := fs.ReadDir(old, "room/users"); err == nil {
		for _, e := range ents {
			if e.IsDir() && e.Name() != p.Account {
				rep.OtherAccounts = append(rep.OtherAccounts, e.Name())
			}
		}
	}
	if ents, err := fs.ReadDir(old, "room/teams"); err == nil {
		for _, e := range ents {
			rep.Skipped = append(rep.Skipped, Skip{Path: path.Join("room/teams", e.Name()), Why: "チームの共有は、ほかの人の持ち物を含む。新しい部屋にはまだチームが無いので運ばない"})
		}
	}

	// 集中の記録は、書庫に写しとして置く(新しい部屋のしくみには読み込まない)。
	if err := collect(old, path.Join(userState, "rhythm"), path.Join("room", "library", "前の部屋", "rhythm"), &copies, &rep); err != nil {
		return rep, err
	}
	// 住人の state の、そのほか。
	if ents, err := fs.ReadDir(old, userState); err == nil {
		for _, e := range ents {
			switch e.Name() {
			case "tasks.jsonl", "rhythm":
			case "focus.json", "status.json", "pomodoro.json", "work_mode":
				rep.Skipped = append(rep.Skipped, Skip{Path: path.Join(userState, e.Name()), Why: "その時々の状態。新しい部屋では welcome と shiori が受け持つ"})
			default:
				rep.Skipped = append(rep.Skipped, Skip{Path: path.Join(userState, e.Name()), Why: "新しい部屋に同じしくみが無い。前の部屋に残してある"})
			}
		}
	}
	// state/ の直下。
	if ents, err := fs.ReadDir(old, "state"); err == nil {
		for _, e := range ents {
			name := e.Name()
			if name == "users" {
				continue
			}
			why, ok := secrets[name]
			if !ok {
				why = "部屋全体の設定や記録。新しい部屋では作り直す。前の部屋に残してある"
			}
			rep.Skipped = append(rep.Skipped, Skip{Path: path.Join("state", name), Why: why})
		}
	}

	// タスクは、新しい形に書き直す。
	tasks, err := convertTasks(old, path.Join(userState, "tasks.jsonl"), &rep)
	if err != nil {
		return rep, err
	}

	sort.Slice(copies, func(i, j int) bool { return copies[i].to < copies[j].to })
	for _, c := range copies {
		rep.Files = append(rep.Files, Moved{From: c.from, To: c.to, Bytes: c.size})
		rep.Bytes += c.size
	}
	sort.Strings(rep.OtherAccounts)
	if len(rep.TaskIDs) == 0 {
		rep.TaskIDs = nil
	}
	if p.DryRun {
		return rep, nil
	}

	// ここから書く。書くのは dst の中だけ。
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return rep, err
	}
	for _, d := range []string{"room/desk", "room/library", "room/achievements", "room/shared_drive", "state"} {
		if err := os.MkdirAll(filepath.Join(dst, filepath.FromSlash(d)), 0o700); err != nil {
			return rep, err
		}
	}
	for _, c := range copies {
		if err := copyOne(old, c, dst); err != nil {
			return rep, fmt.Errorf("%s を運べなかった: %w", c.from, err)
		}
	}
	if len(tasks) > 0 {
		if err := writeJSONL(filepath.Join(dst, "state", "tasks.jsonl"), tasks); err != nil {
			return rep, err
		}
	}
	b, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return rep, err
	}
	if err := os.WriteFile(filepath.Join(dst, "state", ReportFile), append(b, '\n'), 0o600); err != nil {
		return rep, err
	}
	return rep, nil
}

func validAccount(a string) error {
	if a == "" || a == "." || a == ".." || strings.ContainsAny(a, `/\`) {
		return fmt.Errorf("住人の名前が変: %q", a)
	}
	return nil
}

// checkPlaces は、前の部屋と運び先を確かめる。
// 運び先は、前の部屋の中でも、前の部屋を含む場所でもなく、空か、まだ無いこと。
func checkPlaces(src, dst string) (string, string, error) {
	if src == "" || dst == "" {
		return "", "", errors.New("前の部屋(-from)と運び先(-to)の両方が要る")
	}
	s, err := filepath.Abs(src)
	if err != nil {
		return "", "", err
	}
	if s, err = filepath.EvalSymlinks(s); err != nil {
		return "", "", fmt.Errorf("前の部屋を開けない: %w", err)
	}
	if fi, err := os.Stat(s); err != nil || !fi.IsDir() {
		return "", "", fmt.Errorf("前の部屋がフォルダーではない: %s", s)
	}
	d, err := filepath.Abs(dst)
	if err != nil {
		return "", "", err
	}
	// まだ無い運び先は、いちばん近い、ある親で確かめる。
	real := d
	var rest []string
	for {
		r, err := filepath.EvalSymlinks(real)
		if err == nil {
			real = filepath.Join(append([]string{r}, rest...)...)
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", "", err
		}
		parent := filepath.Dir(real)
		if parent == real {
			break
		}
		rest = append([]string{filepath.Base(real)}, rest...)
		real = parent
	}
	if within(real, s) || within(s, real) {
		return "", "", fmt.Errorf("運び先(%s)と前の部屋(%s)が重なっている。別の場所に運ぶ", real, s)
	}
	ents, err := os.ReadDir(real)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return "", "", err
	case len(ents) > 0:
		return "", "", fmt.Errorf("運び先が空ではない: %s。上書きはしないので、空の場所を選ぶ", real)
	}
	return s, real, nil
}

func within(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

type copyJob struct {
	from, to string
	size     int64
	mtime    time.Time
}

// collect は、from の下の普通のファイルを、to の下へ運ぶ予定に入れる。
// リンクや特別なファイルは運ばず、報告に残す。
func collect(old fs.FS, from, to string, jobs *[]copyJob, rep *Report) error {
	if !isDir(old, from) {
		return nil
	}
	return fs.WalkDir(old, from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			rep.Skipped = append(rep.Skipped, Skip{Path: p, Why: "読めなかった: " + err.Error()})
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".trash" {
				rep.Skipped = append(rep.Skipped, Skip{Path: p, Why: "前の部屋のごみ箱。前の部屋に残してある"})
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			rep.Skipped = append(rep.Skipped, Skip{Path: p, Why: "普通のファイルではない(リンクなど)"})
			return nil
		}
		info, err := d.Info()
		if err != nil {
			rep.Skipped = append(rep.Skipped, Skip{Path: p, Why: "読めなかった: " + err.Error()})
			return nil
		}
		rel := strings.TrimPrefix(p, from+"/")
		*jobs = append(*jobs, copyJob{from: p, to: path.Join(to, rel), size: info.Size(), mtime: info.ModTime()})
		return nil
	})
}

func copyOne(old fs.FS, c copyJob, dst string) error {
	in, err := old.Open(c.from)
	if err != nil {
		return err
	}
	defer in.Close()
	target := filepath.Join(dst, filepath.FromSlash(c.to))
	if !within(target, dst) {
		return fmt.Errorf("運び先の外を指している: %s", c.to)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chtimes(target, c.mtime, c.mtime)
}

// 前の部屋のタスクは {at, op: add|done, id: 数, content, due}。
type oldTask struct {
	At      string          `json:"at"`
	Op      string          `json:"op"`
	ID      json.RawMessage `json:"id"`
	Content string          `json:"content"`
	Due     *string         `json:"due"`
}

// 新しい部屋のタスクの一行(world.taskEvent と同じ形)。
type newTask struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	Op      string    `json:"op"`
	Content string    `json:"content,omitempty"`
	Project string    `json:"project,omitempty"`
}

func convertTasks(old fs.FS, name string, rep *Report) ([]newTask, error) {
	f, err := old.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []newTask
	done := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	line := 0
	for sc.Scan() {
		line++
		raw := strings.TrimSpace(sc.Text())
		if raw == "" {
			continue
		}
		skip := func(why string) {
			rep.Skipped = append(rep.Skipped, Skip{Path: fmt.Sprintf("%s:%d", name, line), Why: why})
		}
		var e oldTask
		if err := json.Unmarshal([]byte(raw), &e); err != nil {
			skip("読めない行")
			continue
		}
		at, err := time.Parse(time.RFC3339, e.At)
		if err != nil {
			skip("時刻が読めない")
			continue
		}
		oldID := strings.Trim(string(e.ID), `"`)
		switch e.Op {
		case "add":
			if strings.TrimSpace(e.Content) == "" || oldID == "" {
				skip("中身か id が無い")
				continue
			}
			if _, dup := rep.TaskIDs[oldID]; dup {
				skip("同じ id がもう一度足されている")
				continue
			}
			id := fmt.Sprintf("t%d", rep.Tasks+1)
			rep.TaskIDs[oldID] = id
			rep.Tasks++
			content := e.Content
			if e.Due != nil && strings.TrimSpace(*e.Due) != "" {
				content += "(期日 " + strings.TrimSpace(*e.Due) + ")"
			}
			out = append(out, newTask{ID: id, At: at, Op: "add", Content: content})
		case "done":
			id, ok := rep.TaskIDs[oldID]
			if !ok {
				skip("足されていない id を終えている")
				continue
			}
			if done[id] {
				continue
			}
			done[id] = true
			rep.TasksDone++
			out = append(out, newTask{ID: id, At: at, Op: "done"})
		default:
			skip("知らない op: " + e.Op)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func writeJSONL[T any](file string, rows []T) error {
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	for _, r := range rows {
		b, err := json.Marshal(r)
		if err != nil {
			f.Close()
			return err
		}
		w.Write(append(b, '\n'))
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func isDir(f fs.FS, p string) bool {
	fi, err := fs.Stat(f, p)
	return err == nil && fi.IsDir()
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
