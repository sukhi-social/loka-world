package world

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// きまりの正本(sara)。段1では読むためだけに置き、動かすのは Go の同じきまり。

//go:embed rules/*.sara
var rulesFS embed.FS

// Rule は、部屋に置いたきまりの正本ひとつ。
type Rule struct {
	Name   string `json:"name"` // フックの名前(ファイル名から .sara を除いたもの)
	Text   string `json:"text"`
	SHA256 string `json:"sha256"`
}

// Rules は、置いてあるきまりの正本を、名前の順に返す。
func Rules() []Rule {
	names, _ := fs.Glob(rulesFS, "rules/*.sara")
	sort.Strings(names)
	out := make([]Rule, 0, len(names))
	for _, n := range names {
		b, err := rulesFS.ReadFile(n)
		if err != nil {
			continue
		}
		sum := sha256.Sum256(b)
		out = append(out, Rule{Name: strings.TrimSuffix(path.Base(n), ".sara"), Text: string(b), SHA256: hex.EncodeToString(sum[:])})
	}
	return out
}

// RuleByName は、名前のきまりの正本を返す。
func RuleByName(name string) (Rule, bool) {
	for _, r := range Rules() {
		if r.Name == name {
			return r, true
		}
	}
	return Rule{}, false
}
