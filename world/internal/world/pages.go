package world

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// 公開の頁。住人が申請し、持ち主が窓口で承認する。外に出るのは、申請した時点の写し。

const (
	pageRequests = "page_requests.json"
	pagePublic   = "pages_public.json"
	pageDeny     = "page_deny.json"
)

// Snapshot は、申請した、または公開している頁の写し。
type Snapshot struct {
	Key     string   `json:"key"`
	Title   string   `json:"title"`
	Sources []string `json:"sources"`
	HTML    string   `json:"html"`
	Text    []string `json:"text"`
	SHA256  string   `json:"sha256"`
	By      string   `json:"by,omitempty"`
	At      string   `json:"at"`
}

func (w *World) snapshots(file string) (map[string]Snapshot, error) {
	m := map[string]Snapshot{}
	err := w.readJSON(file, &m)
	return m, err
}

// PageRequest は、公開の申請を置く。同じ名前の前の申請は置きかわる。
func (w *World) PageRequest(s Snapshot) (Snapshot, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	sum := sha256.Sum256([]byte(s.Title + "\x00" + s.HTML))
	s.SHA256, s.At = hex.EncodeToString(sum[:]), w.local(w.now())
	m, err := w.snapshots(pageRequests)
	if err != nil {
		return s, err
	}
	m[s.Key] = s
	return s, w.writeJSON(pageRequests, m, true)
}

// PageRequests は、承認待ち。
func (w *World) PageRequests() (map[string]Snapshot, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.snapshots(pageRequests)
}

// PagesPublic は、公開している頁。
func (w *World) PagesPublic() (map[string]Snapshot, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.snapshots(pagePublic)
}

// PageApprove は、持ち主が読んだ写し(sha)を公開する。
func (w *World) PageApprove(key, sha string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	req, err := w.snapshots(pageRequests)
	if err != nil {
		return err
	}
	s, ok := req[key]
	if !ok || s.SHA256 != sha {
		return errors.New("申請が変わったか、もう無い。読みなおしてから承認する")
	}
	pub, err := w.snapshots(pagePublic)
	if err != nil {
		return err
	}
	pub[key] = s
	if err := w.writeJSON(pagePublic, pub, true); err != nil {
		return err
	}
	delete(req, key)
	return w.writeJSON(pageRequests, req, true)
}

// PageWithdraw は、公開と申請の両方を取り下げる。無ければ false。
func (w *World) PageWithdraw(key string) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	found := false
	for _, file := range []string{pageRequests, pagePublic} {
		m, err := w.snapshots(file)
		if err != nil {
			return false, err
		}
		if _, ok := m[key]; !ok {
			continue
		}
		found = true
		delete(m, key)
		if err := w.writeJSON(file, m, true); err != nil {
			return false, err
		}
	}
	return found, nil
}

// PageDeny は、公開の頁に載せない語と場所。
func (w *World) PageDeny() ([]string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var d []string
	err := w.readJSON(pageDeny, &d)
	return d, err
}

// PageDenySet は、語をひとつ足すか外す。持ち主が窓口からだけ呼ぶ。
func (w *World) PageDenySet(term string, add bool) error {
	term = strings.TrimSpace(term)
	if term == "" || utf8.RuneCountInString(term) > 100 {
		return fmt.Errorf("載せない語は 1〜100 字")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var d []string
	if err := w.readJSON(pageDeny, &d); err != nil {
		return err
	}
	d = slices.DeleteFunc(d, func(x string) bool { return x == term })
	if add {
		d = append(d, term)
	}
	return w.writeJSON(pageDeny, d, true)
}
