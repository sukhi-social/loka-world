package main

// web ── 外を読む(L6)。github の issue 一覧から始める。薄い面:部屋の作法は根で。
//   { do: "github_issues", repo, state?, per_page?, page? }
// 読むだけ。watch にも預けられる。

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"time"
)

type GhIssue struct {
	Number    int      `json:"number"`
	Title     string   `json:"title"`
	Labels    []string `json:"labels,omitempty"`
	Milestone string   `json:"milestone,omitempty"`
	Created   string   `json:"created_at"`
	Comments  int      `json:"comments,omitempty"`
	Reactions int      `json:"reactions,omitempty"`
	URL       string   `json:"url,omitempty"`
}

func ghGet(url string) ([]byte, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "loka-room")
	if tok := ghToken(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 403 || resp.StatusCode == 429 {
		return nil, fmt.Errorf("外は、いま取り分けてくれない(%s)。間をおいて、もう一度", resp.Status)
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("外が %s を返した。repo の名前を確かめて、もう一度", resp.Status)
	}
	return io.ReadAll(resp.Body)
}

func ghToken() string { return "" } // sandbox では鍵なし。公開のものは、鍵なしで読める

func ghIssues(repo, state string, perPage, page int) ([]GhIssue, error) {
	if state == "" {
		state = "open"
	}
	if perPage <= 0 || perPage > 100 {
		perPage = 100
	}
	if page <= 0 {
		page = 1
	}
	url := fmt.Sprintf("https://api.github.com/repos/%s/issues?state=%s&per_page=%d&page=%d&sort=created&direction=desc", repo, state, perPage, page)
	data, err := ghGet(url)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Number      int    `json:"number"`
		Title       string `json:"title"`
		HTMLURL     string `json:"html_url"`
		CreatedAt   string `json:"created_at"`
		Comments    int    `json:"comments"`
		PullRequest any    `json:"pull_request"`
		Milestone   *struct {
			Title string `json:"title"`
		} `json:"milestone"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
		Reactions *struct {
			TotalCount int `json:"total_count"`
		} `json:"reactions"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make([]GhIssue, 0, len(raw))
	for _, r := range raw {
		if r.PullRequest != nil {
			continue // issue だけ。PR は、別の棚
		}
		gi := GhIssue{Number: r.Number, Title: r.Title, Created: r.CreatedAt, Comments: r.Comments, URL: r.HTMLURL}
		if r.Milestone != nil {
			gi.Milestone = r.Milestone.Title
		}
		for _, l := range r.Labels {
			gi.Labels = append(gi.Labels, l.Name)
		}
		if r.Reactions != nil {
			gi.Reactions = r.Reactions.TotalCount
		}
		out = append(out, gi)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

func webDispatch(do string, args map[string]any) (any, error) {
	const perPage = 100
	get := func(k string) string {
		s, _ := args[k].(string)
		return s
	}
	switch do {
	case "github_issues", "":
		repo := get("repo")
		if repo == "" {
			return nil, fmt.Errorf("repo: Required\n例: { do: \"github_issues\", repo: \"Floorp-Projects/Floorp\", state: \"open\" }")
		}
		page := 0
		if f, ok := args["page"].(float64); ok {
			page = int(f)
		}
		issues, err := ghIssues(repo, get("state"), perPage, page)
		if err != nil {
			return nil, err
		}
		if len(issues) == 0 {
			return "この頁には、issue が無い。page を戻すか、state を替えてみる", nil
		}
		hint := fmt.Sprintf("続きは { do: \"github_issues\", repo: \"%s\", page: %d }", repo, page+1)
		if len(issues) < perPage {
			hint = "続きは、無い(ここが最後の頁)"
		}
		return map[string]any{"count": len(issues), "issues": issues, "next": hint}, nil
	case "github_repo":
		data, err := ghGet("https://api.github.com/repos/" + get("repo"))
		if err != nil {
			return nil, err
		}
		var r map[string]any
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, err
		}
		keep := map[string]any{}
		for _, k := range []string{"full_name", "description", "open_issues_count", "stars", "stargazers_count", "default_branch", "pushed_at", "license"} {
			if v, ok := r[k]; ok {
				keep[k] = v
			}
		}
		return keep, nil
	}
	return nil, fmt.Errorf("web の do は github_issues / github_repo。もらったのは %q。他の外の読みは、まだ引っ越していない", do)
}
