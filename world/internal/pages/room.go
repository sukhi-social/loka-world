package pages

import (
	"errors"
	"slices"
	"sort"

	"loka/world/internal/world"
)

// FromWorld は、部屋を Room にする。
type FromWorld struct{ W *world.World }

func (f FromWorld) PageShiori(project string) (string, string, bool, error) {
	s, err := f.W.ShioriGet("", project)
	if err != nil || s == nil {
		return "", "", false, err
	}
	return s.Where, s.Next, true, nil
}

func (f FromWorld) PageTasks(project string) ([]Task, error) {
	ts, err := f.W.TaskList(false)
	var out []Task
	for _, t := range ts {
		if (project == "" || t.Project == project) && len(out) < 50 {
			out = append(out, Task{t.ID, t.Content})
		}
	}
	return out, err
}

func (f FromWorld) PageFile(p string) (string, error) {
	text, truncated, err := f.W.Room.Read(p)
	if err == nil && truncated {
		err = errors.New("大きすぎて読み切れない(64KiB まで)")
	}
	return text, err
}

// Source は、頁の正本を読む。.star と .sara が両方あるときは、決めずに断る。
func (f FromWorld) Source(key string) (ext, src string, err error) {
	var missing error
	found := 0
	for _, e := range []string{Ext, SaraExt} {
		p, perr := SourcePath(key, e)
		if perr != nil {
			return "", "", perr
		}
		text, rerr := f.PageFile(p)
		if rerr != nil {
			missing = rerr
			continue
		}
		ext, src = e, text
		found++
	}
	switch found {
	case 0:
		return "", "", missing
	case 1:
		return ext, src, nil
	}
	return "", "", errors.New("同じ名前の .star と .sara がある。片方にする: " + key)
}

// List は、机にある頁の名前。
func (f FromWorld) List() ([]string, error) {
	es, err := f.W.Room.Tree("desk", 3)
	var out []string
	for _, e := range es {
		if !e.Dir {
			if k, _, err := ParsePath(e.Path); err == nil {
				out = append(out, k)
			}
		}
	}
	sort.Strings(out)
	return slices.Compact(out), err
}
