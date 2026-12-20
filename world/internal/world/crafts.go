package world

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"loka/world/internal/craft"
)

// 道具の育て方の記録。試しの道具は住人の机(desk/<project>/tools/)にあり、住人が書き換えられる。
// 上がった道具は部屋の記録(state/tools/)に写し、住人の手は届かない。上げるのは持ち主だけ(窓口から)。
//
//	住人: craft の propose で「上げてほしい」と頼む(そのときの中身の sha256 を残す)
//	持ち主: 窓口で本文を読み、同じ sha256 のものを上げる。頼んだあとに中身が変わっていれば、上げられない
//	住人: 次の返事の終わりで「道具 x が上がった」と一度だけ知る

const MaxCraftNote = 200

type craftEvent struct {
	At      string `json:"at"`
	Kind    string `json:"kind"` // proposed / promoted
	Name    string `json:"name"`
	Project string `json:"project"`
	SHA256  string `json:"sha256"`
	Note    string `json:"note,omitempty"`
}

type craftsSeen struct {
	Seen int `json:"seen"`
}

// Proposal は、上げてほしいと頼まれている道具。
type Proposal struct {
	Name    string `json:"name"`
	Project string `json:"project"`
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Note    string `json:"note,omitempty"`
	At      string `json:"at"`
	Changed bool   `json:"changed,omitempty"` // 頼んだあとに中身が変わった(このままでは上げられない)
}

// Promoted は、上がった道具。
type Promoted struct {
	Name   string `json:"name"`
	From   string `json:"from"` // どの案件で育ったか
	SHA256 string `json:"sha256"`
	At     string `json:"at"`
	Note   string `json:"note,omitempty"`
}

func shaHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// trialSource は、試しの道具の本文を読む。
func (w *World) trialSource(project, name string) ([]byte, error) {
	text, trunc, err := w.Room.Read(craft.TrialPath(project, name))
	if err != nil {
		return nil, err
	}
	if trunc || len(text) > craft.MaxSource {
		return nil, fmt.Errorf("道具の本文は %d KiB まで", craft.MaxSource/1024)
	}
	return []byte(text), nil
}

// TrialSource は、試しの道具の本文(desk/<project>/tools/<name>.star)。
func (w *World) TrialSource(trialPath string) (project, name string, src []byte, err error) {
	project, name, err = craft.ParseTrialPath(trialPath)
	if err != nil {
		return "", "", nil, err
	}
	src, err = w.trialSource(project, name)
	return project, name, src, err
}

// CraftPropose は、試しの道具を「上げてほしい」と頼む。
func (w *World) CraftPropose(trialPath, note string) (Proposal, error) {
	project, name, src, err := w.TrialSource(trialPath)
	if err != nil {
		return Proposal{}, err
	}
	note = strings.Join(strings.Fields(note), " ")
	if note == "" {
		return Proposal{}, errors.New("note に、何をする道具か・なぜ上げたいかを一言書く(持ち主が読む)")
	}
	if len([]rune(note)) > MaxCraftNote {
		return Proposal{}, fmt.Errorf("note は %d 字まで", MaxCraftNote)
	}
	ev := craftEvent{At: w.local(w.now()), Kind: "proposed", Name: name, Project: project, SHA256: shaHex(src), Note: note}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.appendJSONL("crafts.jsonl", ev); err != nil {
		return Proposal{}, err
	}
	return Proposal{Name: name, Project: project, Path: craft.TrialPath(project, name), SHA256: ev.SHA256, Note: note, At: ev.At}, nil
}

func (w *World) craftEvents() ([]craftEvent, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return readJSONL[craftEvent](w, "crafts.jsonl")
}

// CraftPending は、まだ上がっていない頼み(名前ごとに新しいもの)。
func (w *World) CraftPending() ([]Proposal, error) {
	evs, err := w.craftEvents()
	if err != nil {
		return nil, err
	}
	latest := map[string]craftEvent{}
	var order []string
	for _, e := range evs {
		switch e.Kind {
		case "proposed":
			if _, ok := latest[e.Name]; !ok {
				order = append(order, e.Name)
			}
			latest[e.Name] = e
		case "promoted":
			if p, ok := latest[e.Name]; ok && p.SHA256 == e.SHA256 {
				delete(latest, e.Name)
			}
		}
	}
	var out []Proposal
	for _, n := range order {
		e, ok := latest[n]
		if !ok {
			continue
		}
		p := Proposal{Name: e.Name, Project: e.Project, Path: craft.TrialPath(e.Project, e.Name), SHA256: e.SHA256, Note: e.Note, At: e.At}
		if src, err := w.trialSource(e.Project, e.Name); err != nil || shaHex(src) != e.SHA256 {
			p.Changed = true
		}
		out = append(out, p)
	}
	return out, nil
}

// CraftPromote は、窓口から持ち主が道具を上げる。sha は持ち主が読んだ本文のもの。
func (w *World) CraftPromote(name, sha string) (Promoted, error) {
	if err := craft.ValidName(name); err != nil {
		return Promoted{}, err
	}
	pending, err := w.CraftPending()
	if err != nil {
		return Promoted{}, err
	}
	var p *Proposal
	for i := range pending {
		if pending[i].Name == name {
			p = &pending[i]
		}
	}
	if p == nil {
		return Promoted{}, fmt.Errorf("%s は頼まれていない(住人が craft の propose で頼んでから上げる)", name)
	}
	if p.SHA256 != sha {
		return Promoted{}, errors.New("読んだ本文と頼まれた本文が違う。窓口を開き直して、読み直してから上げる")
	}
	src, err := w.trialSource(p.Project, name)
	if err != nil {
		return Promoted{}, err
	}
	if shaHex(src) != sha {
		return Promoted{}, errors.New("頼まれたあとに中身が変わっている。住人に、もう一度 propose してもらう")
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.state.MkdirAll("tools/.old", 0o700); err != nil {
		return Promoted{}, err
	}
	dst := path.Join("tools", name+craft.SourceExt)
	if _, err := w.state.Stat(dst); err == nil {
		old := path.Join("tools/.old", fmt.Sprintf("%s.%s%s", name, w.now().UTC().Format("20060102-150405"), craft.SourceExt))
		if err := w.state.Rename(dst, old); err != nil {
			return Promoted{}, err
		}
	}
	tmp := dst + ".tmp"
	if err := w.state.WriteFile(tmp, src, 0o400); err != nil {
		return Promoted{}, err
	}
	if err := w.state.Rename(tmp, dst); err != nil {
		return Promoted{}, err
	}
	ev := craftEvent{At: w.local(w.now()), Kind: "promoted", Name: name, Project: p.Project, SHA256: sha, Note: p.Note}
	if err := w.appendJSONL("crafts.jsonl", ev); err != nil {
		return Promoted{}, err
	}
	return Promoted{Name: name, From: p.Project, SHA256: sha, At: ev.At, Note: p.Note}, nil
}

// CraftPromoted は、上がった道具(名前ごとに新しい版)。
func (w *World) CraftPromoted() ([]Promoted, error) {
	evs, err := w.craftEvents()
	if err != nil {
		return nil, err
	}
	latest := map[string]Promoted{}
	var order []string
	for _, e := range evs {
		if e.Kind != "promoted" {
			continue
		}
		if _, ok := latest[e.Name]; !ok {
			order = append(order, e.Name)
		}
		latest[e.Name] = Promoted{Name: e.Name, From: e.Project, SHA256: e.SHA256, At: e.At, Note: e.Note}
	}
	out := make([]Promoted, 0, len(order))
	for _, n := range order {
		out = append(out, latest[n])
	}
	return out, nil
}

// PromotedSource は、上がった道具の本文。上がったときの sha256 と違えば断る。
func (w *World) PromotedSource(name string) ([]byte, Promoted, error) {
	if err := craft.ValidName(name); err != nil {
		return nil, Promoted{}, err
	}
	all, err := w.CraftPromoted()
	if err != nil {
		return nil, Promoted{}, err
	}
	for _, p := range all {
		if p.Name != name {
			continue
		}
		w.mu.Lock()
		src, err := w.state.ReadFile(path.Join("tools", name+craft.SourceExt))
		w.mu.Unlock()
		if errors.Is(err, fs.ErrNotExist) {
			return nil, p, fmt.Errorf("%s の本文が見つからない。持ち主に知らせる", name)
		}
		if err != nil {
			return nil, p, err
		}
		if shaHex(src) != p.SHA256 {
			return nil, p, fmt.Errorf("%s は上がったときと中身が違う。動かさない。持ち主に知らせる", name)
		}
		return src, p, nil
	}
	return nil, Promoted{}, fmt.Errorf("%s という上がった道具は無い。craft の list で見る", name)
}

// CraftTrials は、机の中の試しの道具(desk/<project>/tools/*.star)。
func (w *World) CraftTrials() ([]string, error) {
	es, err := w.Room.Tree("desk", 3)
	if err != nil {
		return nil, nil // 机がまだ無い
	}
	var out []string
	for _, e := range es {
		if e.Dir {
			continue
		}
		if _, _, err := craft.ParseTrialPath(e.Path); err == nil {
			out = append(out, e.Path)
		}
	}
	return out, nil
}

// unseenPromotionsLocked は、住人にまだ知らせていない「上がった」を返す。w.mu を持って呼ぶ。
func (w *World) unseenPromotionsLocked(own *int) ([]string, error) {
	evs, err := readJSONL[craftEvent](w, "crafts.jsonl")
	if err != nil {
		return nil, err
	}
	var s craftsSeen
	if err := w.readJSON("crafts_seen.json", &s); err != nil {
		return nil, err
	}
	from := s.Seen
	if own != nil {
		from = *own
		*own = len(evs)
	}
	if from > len(evs) {
		from = 0
	}
	var names []string
	for _, e := range evs[from:] {
		if e.Kind == "promoted" {
			names = append(names, e.Name)
		}
	}
	if len(evs) == from {
		return nil, nil
	}
	return names, w.writeJSON("crafts_seen.json", craftsSeen{Seen: len(evs)}, false)
}
