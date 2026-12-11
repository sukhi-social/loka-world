package gate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"loka/world/internal/clock"
)

// PendingFor は、下書きを預かる長さ。過ぎたら、下書きからやりなおす。
const PendingFor = 15 * time.Minute

// Gate は、預かりの棚と検査。
type Gate struct {
	root    *os.Root
	clock   clock.Clock
	checker Checker
	lookup  func(string) string
	mu      sync.Mutex
}

// Open は、dir を預かりの棚にする。checker が nil なら、本文のあるものは出さない。
func Open(dir string, c clock.Clock, checker Checker, lookup func(string) string) (*Gate, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Gate{root: r, clock: c, checker: checker, lookup: lookup}, nil
}

// Item は、門に渡すもの。
type Item struct {
	Tool string         // 内部の名前(例: sukhi_post)。hash に入る
	Args map[string]any // hash に入る引数
	Text string         // 外に出る本文。Jev が読むのは、ここだけ
	Scan []string       // 鍵の形を探すもの(本文のほかに、外へ出るファイルの中身など。外へは送らない)
}

// Outcome は、下書きの結果。
type Outcome struct {
	Status      string         `json:"status"` // pending か held
	Executed    bool           `json:"executed"`
	ID          string         `json:"id,omitempty"`
	Hash        string         `json:"hash,omitempty"`
	ExpiresAt   string         `json:"expires_at,omitempty"`
	Reason      string         `json:"reason,omitempty"`
	Checks      map[string]any `json:"checks"`
	HowToAccept string         `json:"how_to_accept,omitempty"`
}

type pending struct {
	ID        string         `json:"id"`
	Tool      string         `json:"tool"`
	Args      map[string]any `json:"args"`
	Hash      string         `json:"hash"`
	CreatedAt time.Time      `json:"created_at"`
	ExpiresAt time.Time      `json:"expires_at"`
}

var idRe = regexp.MustCompile(`^pd_[0-9a-f]{12}$`)

// Draft は、一段め。実行せずに検査し、通れば預かる。
func (g *Gate) Draft(ctx context.Context, it Item) (Outcome, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.clock.Now()
	g.sweep(now)

	checks := map[string]any{}
	found := SecretFindings(append([]string{it.Text}, it.Scan...), g.lookup)
	checks["fixed"] = map[string]any{"ok": len(found) == 0, "found": found}
	if len(found) > 0 {
		return Outcome{Status: "held", Checks: checks,
			Reason: "鍵やトークンの形が入っている(" + strings.Join(found, "、") + ")。検査には渡していない。取り除いてから、下書きからやりなおす"}, nil
	}

	if strings.TrimSpace(it.Text) == "" {
		checks["jev"] = map[string]any{"skipped": "読む本文が無い"}
	} else {
		var v Verdict
		if g.checker == nil {
			v = Verdict{Reason: "検査の鍵(TYPESAFE_API_KEY)が無い"}
		} else {
			v = g.checker.Check(ctx, it.Tool, it.Text)
		}
		checks["jev"] = v
		if !v.Answered {
			return Outcome{Status: "held", Checks: checks,
				Reason: "本文を検査できなかった(" + v.Reason + ")。検査できないものは出さない。持ち主に伝えて、検査が使えるようにしてもらう"}, nil
		}
		if v.Held {
			return Outcome{Status: "held", Checks: checks,
				Reason: joinWhy(v.Why) + "。言い方や中身を見直して、下書きからやりなおす"}, nil
		}
	}

	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Outcome{}, err
	}
	p := pending{
		ID: "pd_" + hex.EncodeToString(b[:]), Tool: it.Tool, Args: it.Args,
		Hash: HashOf(it.Tool, it.Args), CreatedAt: now, ExpiresAt: now.Add(PendingFor),
	}
	raw, _ := json.Marshal(p)
	if err := g.root.WriteFile(p.ID+".json", raw, 0o600); err != nil {
		return Outcome{}, err
	}
	return Outcome{
		Status: "pending", Checks: checks, ID: p.ID, Hash: p.Hash,
		ExpiresAt:   p.ExpiresAt.UTC().Format(time.RFC3339),
		HowToAccept: "読んだうえで、同じ道具を、同じ引数と id・hash を足して呼びなおすと、一回だけ実行される。引数を変えたら、下書きからやりなおし。",
	}, nil
}

// Accept は、二段め。預かりを一回だけ取り出し、道具と引数が下書きと同じなら nil を返す。
// nil のあとで、呼ぶ側が実行する。
func (g *Gate) Accept(tool string, args map[string]any, id, hash string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !idRe.MatchString(id) {
		return errors.New("id の形が違う(pd_ と12桁)。下書きの返事にある id をそのまま渡す")
	}
	name := id + ".json"
	taken := name + ".used"
	if err := g.root.Rename(name, taken); err != nil {
		return errors.New("その下書きは無い(期限が切れたか、もう使った)。下書きからやりなおす")
	}
	defer g.root.Remove(taken)
	raw, err := g.root.ReadFile(taken)
	if err != nil {
		return err
	}
	var p pending
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("下書きを読めなかった: %v。下書きからやりなおす", err)
	}
	if !g.clock.Now().Before(p.ExpiresAt) {
		return errors.New("その下書きは期限が切れた。下書きからやりなおす")
	}
	if p.Tool != tool || p.Hash != hash || HashOf(tool, args) != p.Hash {
		return errors.New("道具や引数が、下書きと違う。本文を直したなら、検査からやりなおす(この下書きは使えなくなった)")
	}
	return nil
}

// sweep は、期限の切れた下書きと、使い残しを片づける。g.mu を持って呼ぶ。
func (g *Gate) sweep(now time.Time) {
	entries, err := fs.ReadDir(g.root.FS(), ".")
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasSuffix(name, ".used") {
			_ = g.root.Remove(name)
			continue
		}
		raw, err := g.root.ReadFile(name)
		if err != nil {
			continue
		}
		var p pending
		if json.Unmarshal(raw, &p) == nil && !now.Before(p.ExpiresAt) {
			_ = g.root.Remove(name)
		}
	}
}
