// Package gate は、外に出すものの二段の門(docs/world-design.md 段階 2)。
//
// 一段め: 下書き。実行せずに預かり、検査する(鍵の形・Jev)。通れば id と hash を返す。
// 二段め: 同じ道具を、同じ引数と accept(id・hash)で呼びなおしたときだけ、一回だけ実行する。
//
// hash は、いまの部屋の node/outgoing.mjs と byte で同じ canonical JSON + sha256
// (go/gate から運んだ)。docs/port/hash-vectors.json で検算する。
package gate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Canonical renders v the way Node's JSON.stringify + key-sort does:
// object keys sorted, undefined dropped (JSON nil at the top level becomes `null`),
// no HTML escaping, integers without a decimal point.
func Canonical(v any) string {
	var b strings.Builder
	writeCanonical(&b, v)
	return b.String()
}

func writeCanonical(b *strings.Builder, v any) {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k, val := range t {
			if val == nil {
				// JSON には undefined が無い。Go では nil と undefined を区別できないので、
				// 門への入口(port/bridge)は、undefined 相当の鍵を落としてから渡す。
				// ここでは nil は「書かれた null」として残す。
				keys = append(keys, k)
				continue
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSONString(b, k)
			b.WriteByte(':')
			writeCanonical(b, t[k])
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, e := range t {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCanonical(b, e)
		}
		b.WriteByte(']')
	case string:
		writeJSONString(b, t)
	case nil:
		b.WriteString("null")
	case bool:
		if t {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case float64, float32, int, int64:
		n, _ := toJsonNumber(v)
		b.WriteString(n)
	default:
		// 到らない道。門に渡るものは、JSON から来たものだけ。
		b.WriteString("null")
	}
}

// toJsonNumber renders a number the way JavaScript's JSON.stringify does:
// integers without a fraction, exponent form with a leading zero (1e+21).
func toJsonNumber(v any) (string, bool) {
	switch n := v.(type) {
	case int:
		return fmt.Sprintf("%d", n), true
	case int64:
		return fmt.Sprintf("%d", n), true
	case float64:
		return formatFloat(n), true
	case float32:
		return formatFloat(float64(n)), true
	}
	return "", false
}

func formatFloat(f float64) string {
	// JavaScript の JSON.stringify は -0 を "0" と書く。Go の encoding/json は "-0"。
	if f == 0 {
		return "0"
	}
	// encoding/json は、float64 を JS の Number#toString と同じ形で出す:
	// 最短の桁(往復できる最小)、1e-6 <= |f| < 1e21 は小数の形、その外は指数の形で、
	// 指数の 0 埋めを落とす(1e-07 ではなく 1e-7)。%e は 6 桁に丸めるので、使わない。
	out, _ := json.Marshal(f)
	return string(out)
}

func writeJSONString(b *strings.Builder, s string) {
	var out strings.Builder
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	b.WriteString(strings.TrimSuffix(out.String(), "\n"))
}

// HashOf is the gate's needle: sha256(canonical({tool, args})).
func HashOf(tool string, args map[string]any) string {
	full := map[string]any{"tool": tool, "args": args}
	sum := sha256.Sum256([]byte(Canonical(full)))
	return hex.EncodeToString(sum[:])
}
