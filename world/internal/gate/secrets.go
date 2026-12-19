package gate

import (
	"regexp"
	"sort"
	"strings"
)

// 決まった検査。鍵やトークンの形が入っていたら、Jev に渡す前に止める。
// 形は node/outgoing.mjs の SECRET_SHAPES と同じ。
var secretShapes = []struct {
	label string
	re    *regexp.Regexp
}{
	{"秘密鍵", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{"sk- の鍵", regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`)},
	{"GitHub のトークン", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})`)},
	{"Slack のトークン", regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}`)},
	{"AWS のアクセスキー", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{"JWT", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)},
	{"Bearer トークン", regexp.MustCompile(`\bBearer\s+[A-Za-z0-9._~+/=-]{20,}`)},
	{"鍵らしい代入", regexp.MustCompile(`(?i)(?:api[_-]?key|access[_-]?token|secret|password|passwd|token)\w*["']?\s*[:=]\s*["']?[A-Za-z0-9._~+/=-]{12,}`)},
}

// OwnSecretEnv は、この部屋が持っている鍵の名前。値そのものが入っていたら止める。
var OwnSecretEnv = []string{"WORLD_TOKEN", "WORLD_WINDOW_KEY", "SUKHI_TOKEN", "MATRIX_TOKEN", "TYPESAFE_API_KEY", "GITHUB_TOKEN"}

// SecretFindings は、strings に入っている鍵の形の名前を返す。lookup は環境変数を引く。
func SecretFindings(strs []string, lookup func(string) string) []string {
	joined := strings.Join(strs, "\n")
	found := map[string]bool{}
	for _, s := range secretShapes {
		if s.re.MatchString(joined) {
			found[s.label] = true
		}
	}
	if lookup != nil {
		for _, name := range OwnSecretEnv {
			if v := lookup(name); len(v) >= 12 && strings.Contains(joined, v) {
				found["この部屋の鍵("+name+")"] = true
			}
		}
	}
	out := make([]string, 0, len(found))
	for k := range found {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
