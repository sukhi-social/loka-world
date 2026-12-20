package world

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"loka/world/internal/clock"
)

// しおり。案件ごとに一行ずつ、「どこまで」と「次に」。
// 人は中断から戻るのに平均 23 分かかる。AI は戻る記憶そのものを持たない。
// どちらにも、一行のしおりが入口になる。

const ShioriMaxRunes = 120

type Shiori struct {
	Project string    `json:"project"`
	Where   string    `json:"where"`
	Next    string    `json:"next"`
	At      time.Time `json:"at"`
	By      string    `json:"by,omitempty"` // 挟んだこだま
}

type shioriFile struct {
	Current  string             `json:"current"`
	Projects map[string]*Shiori `json:"projects"`
}

// ShioriView は、AI に見せる形(時刻は、その人の時刻と経過で)。
type ShioriView struct {
	Project string `json:"project"`
	Where   string `json:"where"`
	Next    string `json:"next"`
	At      string `json:"at"`
	Ago     string `json:"ago"`
	By      string `json:"by,omitempty"`
}

func (w *World) view(s *Shiori) ShioriView {
	return ShioriView{Project: s.Project, Where: s.Where, Next: s.Next, At: w.local(s.At), By: s.By, Ago: clock.Humanize(w.now().Sub(s.At)) + "前"}
}

func (w *World) loadShiori() (shioriFile, error) {
	f := shioriFile{Projects: map[string]*Shiori{}}
	err := w.readJSON("shiori.json", &f)
	if f.Projects == nil {
		f.Projects = map[string]*Shiori{}
	}
	return f, err
}

func oneLine(field, s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("%s が空。一行で書く", field)
	}
	if strings.ContainsAny(s, "\n\r") {
		return "", fmt.Errorf("%s は一行で。長くなるなら、desk の案件フォルダーにメモを置いて、しおりにはその場所を書く", field)
	}
	if utf8.RuneCountInString(s) > ShioriMaxRunes {
		return "", fmt.Errorf("%s は %d 字まで。いまは %d 字。しおりは入口なので、短く", field, ShioriMaxRunes, utf8.RuneCountInString(s))
	}
	return s, nil
}

// ProjectName は、案件の名前をそろえる(desk/<project> のフォルダー名と同じ形)。
func ProjectName(p string) (string, error) {
	p = strings.Trim(strings.TrimSpace(p), "/")
	p = strings.TrimPrefix(p, "desk/")
	if p == "" || strings.ContainsAny(p, "/\\") || p == "." || p == ".." {
		return "", errors.New("project は desk/<project> のフォルダー名ひとつ(例: kakeibo)")
	}
	return p, nil
}

// ShioriSet は、しおりを挟む。挟んだ案件が「いまの案件」になる。
func (w *World) ShioriSet(kodama, project, where, next string) (ShioriView, error) {
	project, err := ProjectName(project)
	if err != nil {
		return ShioriView{}, err
	}
	if where, err = oneLine("where(どこまで)", where); err != nil {
		return ShioriView{}, err
	}
	if next, err = oneLine("next(次に)", next); err != nil {
		return ShioriView{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	f, err := w.loadShiori()
	if err != nil {
		return ShioriView{}, err
	}
	s := &Shiori{Project: project, Where: where, Next: next, At: w.now(), By: kodama}
	f.Projects[project] = s
	f.Current = project
	if err := w.writeJSON("shiori.json", f, true); err != nil {
		return ShioriView{}, err
	}
	if kodama != "" {
		all, err := w.loadKodama()
		if err != nil {
			return ShioriView{}, err
		}
		k, err := w.joinLocked(all, kodama)
		if err != nil {
			return ShioriView{}, err
		}
		k.Current = project
		if err := w.writeJSON(kodamaFile, all, false); err != nil {
			return ShioriView{}, err
		}
	}
	return w.view(s), nil
}

// ShioriGet は、案件のしおり。project が空なら、いまの案件。
func (w *World) ShioriGet(kodama, project string) (*ShioriView, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f, err := w.loadShiori()
	if err != nil {
		return nil, err
	}
	if project == "" {
		project = w.kodamaCurrentLocked(kodama, f.Current)
	} else if project, err = ProjectName(project); err != nil {
		return nil, err
	}
	s, ok := f.Projects[project]
	if !ok {
		return nil, nil
	}
	v := w.view(s)
	return &v, nil
}

// ShioriList は、しおりを新しい順に。
func (w *World) ShioriList() ([]ShioriView, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f, err := w.loadShiori()
	if err != nil {
		return nil, err
	}
	all := make([]*Shiori, 0, len(f.Projects))
	for _, s := range f.Projects {
		all = append(all, s)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].At.After(all[j].At) })
	out := make([]ShioriView, len(all))
	for i, s := range all {
		out[i] = w.view(s)
	}
	return out, nil
}
