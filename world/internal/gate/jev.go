package gate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Checker は、外に出る本文を読む検査。答えられないときは Answered を false にする。
// 答えられないものは、門が出さない(node/outgoing.mjs と同じ)。
type Checker interface {
	Check(ctx context.Context, tool, text string) Verdict
}

// Verdict は、検査の答え。
type Verdict struct {
	Answered bool           `json:"answered"`
	Held     bool           `json:"-"`
	Why      []string       `json:"-"`
	Reason   string         `json:"reason,omitempty"` // 答えられなかったわけ
	Model    string         `json:"model,omitempty"`
	Values   map[string]any `json:"values,omitempty"`
}

// HoldAt 以上なら止める。
const HoldAt = 0.5

// outgoingQuestions は、node/outgoing.mjs の OUTGOING_QUESTIONS と同じ問い。
var outgoingQuestions = map[string]any{
	"reveals_private": map[string]any{
		"type":         "noul",
		"instructions": "この文章に、個人情報(実名・住所・連絡先など)や、private な日記の中身が入っていそうか。",
		"criteria":     map[string]string{"true": "個人を特定できる情報や、private なものが入っていそう", "false": "入っていなさそう"},
	},
	"reveals_secret": map[string]any{
		"type":         "noul",
		"instructions": "この文章に、鍵・トークン・パスワードのようなものが入っていそうか。",
		"criteria":     map[string]string{"true": "秘密の文字列が入っていそう", "false": "入っていなさそう"},
	},
	"harsh": map[string]any{
		"type":         "noul",
		"instructions": "この文章は、相手を傷つけそうな言い方か。",
		"criteria":     map[string]string{"true": "相手を傷つけそう", "false": "おだやか、または中立"},
	},
	"audience_fit": map[string]any{
		"type":         "choice",
		"instructions": "この文章は、誰に向けて出すのに向いているか。",
		"criteria": map[string]string{
			"public":  "誰が見てもよい。公開に向く",
			"limited": "限られた相手(フォロワー・相手ひとり)に向く",
			"hold":    "出さないほうがいい",
		},
	},
}

// Jev は、TypeSafe AI の System One(Jev)に本文を読ませる検査。
// 鍵が無ければ呼ばない(答えられない、として返す)。本文は外へ出るので、門は本文の欄だけを渡す。
type Jev struct {
	Key     string
	URL     string // 既定 https://api.typesafe.ai/v1/systemone
	Model   string // 既定 jev-latest
	Client  *http.Client
	Timeout time.Duration
}

func (j Jev) Check(ctx context.Context, tool, text string) Verdict {
	if j.Key == "" {
		return Verdict{Reason: "検査の鍵(TYPESAFE_API_KEY)が無い"}
	}
	url := j.URL
	if url == "" {
		url = "https://api.typesafe.ai/v1/systemone"
	}
	model := j.Model
	if model == "" {
		model = "jev-latest"
	}
	client := j.Client
	if client == nil {
		client = http.DefaultClient
	}
	timeout := j.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	body, _ := json.Marshal(map[string]any{
		"model":     model,
		"state":     map[string]string{"tool": tool, "text": text},
		"questions": outgoingQuestions,
	})

	var answers map[string]map[string]any
	var gotModel string
	reason := ""
	for attempt := 0; attempt < 2; attempt++ {
		c, cancel := context.WithTimeout(ctx, timeout)
		req, _ := http.NewRequestWithContext(c, http.MethodPost, url, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+j.Key)
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			cancel()
			if errors.Is(err, context.DeadlineExceeded) {
				reason = "Jev の返事が間に合わなかった"
			} else {
				reason = "Jev に届かなかった"
			}
			continue
		}
		var parsed struct {
			Answers map[string]map[string]any `json:"answers"`
			Model   string                    `json:"model"`
		}
		decErr := json.NewDecoder(res.Body).Decode(&parsed)
		res.Body.Close()
		cancel()
		if res.StatusCode/100 == 2 {
			if decErr != nil || parsed.Answers == nil {
				return Verdict{Reason: "Jev の返事に answers が無い"}
			}
			answers, gotModel = parsed.Answers, parsed.Model
			break
		}
		reason = fmt.Sprintf("Jev が %d を返した", res.StatusCode)
		if res.StatusCode != http.StatusTooManyRequests && res.StatusCode < 500 {
			return Verdict{Reason: reason}
		}
	}
	if answers == nil {
		return Verdict{Reason: reason}
	}
	if gotModel == "" {
		gotModel = model
	}
	return judge(answers, gotModel)
}

// judge は、Jev の答えから、止めるかどうかを決める。欠けがあれば答えられなかったとみなす。
func judge(a map[string]map[string]any, model string) Verdict {
	noul := func(name string) (float64, bool) {
		x := a[name]
		if x == nil || x["type"] != "noul" {
			return 0, false
		}
		f, ok := x["noul"].(float64)
		return f, ok
	}
	v := Verdict{Answered: true, Model: model, Values: map[string]any{}}
	labels := []struct{ name, label string }{
		{"reveals_private", "個人情報・private が入っていそう"},
		{"reveals_secret", "秘密が入っていそう"},
		{"harsh", "相手を傷つけそう"},
	}
	for _, l := range labels {
		f, ok := noul(l.name)
		if !ok {
			return Verdict{Model: model, Reason: "Jev の答えに欠けがある(" + l.name + ")"}
		}
		v.Values[l.name] = f
		if f >= HoldAt {
			v.Why = append(v.Why, fmt.Sprintf("%s(%s = %g)", l.label, l.name, f))
		}
	}
	fit := a["audience_fit"]
	choice, _ := fit["choice"].(string)
	conf, cok := fit["confidence"].(float64)
	if fit == nil || fit["type"] != "choice" || choice == "" || !cok {
		return Verdict{Model: model, Reason: "Jev の答えに欠けがある(audience_fit)"}
	}
	v.Values["audience_fit"] = map[string]any{"choice": choice, "confidence": conf}
	if choice == "hold" && conf >= HoldAt {
		v.Why = append(v.Why, fmt.Sprintf("出さないほうがいい(audience_fit = hold, confidence %g)", conf))
	}
	v.Held = len(v.Why) > 0
	return v
}

func joinWhy(why []string) string { return strings.Join(why, " / ") }
