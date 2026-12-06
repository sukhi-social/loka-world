package main

// 机の、手。hako/room.rb の作法:root の下だけ、消さない(.trash へ)、見せない(.trash・.log)。
// ここでは、desk/ の中だけを許す。

import (
	"fmt"
	"os"
	"path"
	"strings"
	"time"
)

// deskPath は、desk/ の下に通る道だけを通す。
func deskPath(rel string) (string, error) {
	rel = strings.TrimPrefix(path.Clean("/" + rel)[1:], "desk/")
	if rel == "" || rel == "." {
		return "", fmt.Errorf("path: desk/ の中の道を指定する(例: desk/<project>/note.md)")
	}
	return path.Join("desk", rel), nil
}

func (b *Box) DeskRead(rel string) (string, error) {
	p, err := deskPath(rel)
	if err != nil {
		return "", err
	}
	text, err := b.Read(p)
	if err != nil {
		return "", err
	}
	if text == "" {
		return "", fmt.Errorf("%s は、まだ無い。desk_tree で、机を見てみる", rel)
	}
	return text, nil
}

func (b *Box) DeskWrite(rel, text string) (string, string, error) {
	p, err := deskPath(rel)
	if err != nil {
		return "", "", err
	}
	if strings.TrimSpace(text) == "" {
		return "", "", fmt.Errorf("text: Required\n書きたいものを、text に")
	}
	return b.Write(p, text, time.Now())
}

func (b *Box) DeskMv(from, to string) (string, error) {
	src, err := deskPath(from)
	if err != nil {
		return "", err
	}
	dst, err := deskPath(to)
	if err != nil {
		return "", err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, err := b.root.Stat(src); err != nil {
		return "", fmt.Errorf("%s は、無い。desk_tree で確かめて、もう一度", from)
	}
	if err := b.root.MkdirAll(path.Dir(dst), 0o700); err != nil {
		return "", err
	}
	// 行き先に既に在れば、前のものを trash へ(消さない)。
	if _, err := b.root.Stat(dst); err == nil {
		trashDir := path.Join(".trash", path.Dir(dst))
		_ = b.root.MkdirAll(trashDir, 0o700)
		_ = b.root.Rename(dst, path.Join(trashDir, fmt.Sprintf("%s.%s", path.Base(dst), time.Now().Format("20060102-150405.000000000"))))
	}
	if err := b.root.Rename(src, dst); err != nil {
		return "", err
	}
	return dst, nil
}

// DeskTree は、机の見取り。desk がまだ無くても、はじまりとして返す。
func (b *Box) DeskTree() ([]string, error) {
	if _, err := os.Stat(b.dir); err != nil {
		return nil, err
	}
	return b.Tree("desk", 2)
}
