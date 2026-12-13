package anititleparser

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewWithPatchDir(t *testing.T) {
	dir := t.TempDir()

	// 1. 空目录可正常加载（使用内置默认规则）
	pEmpty, err := NewWithPatchDir(dir)
	if err != nil {
		t.Fatalf("empty patch dir failed: %v", err)
	}
	if got := pEmpty.Parse("[LoliHouse] 2.5次元的诱惑 - 01 [1080p]"); got.Title != "2.5次元的诱惑" || got.Episode != 1 {
		t.Fatalf("empty dir parse unexpected: %+v", got)
	}

	// 2. 放入多个用户自定义 .toml 补丁文件、非 toml 文件与子目录
	patch1 := `
[group]
values = ["我的测试字幕组"]

[media.source]
values  = ["MyStream"]
aliases = { "mystream-hd" = "MyStream" }

[patch]
keep = ["神秘★番剧☆名称"]

[[patch.replace]]
from = "[奇葩前缀]"
to   = ""

[[patch.override]]
when     = ["神仙野生标题"]
title_zh = "旧标题"
`
	patch2 := `
[[patch.override]]
when     = ["神仙野生标题"]
title_zh = "最终修正标题"
season   = 3
`
	if err := os.WriteFile(filepath.Join(dir, "01_custom.toml"), []byte(patch1), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "02_override.toml"), []byte(patch2), 0644); err != nil {
		t.Fatal(err)
	}
	// 应忽略非 .toml 文件和子目录
	if err := os.WriteFile(filepath.Join(dir, "README.txt"), []byte("not toml"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0755); err != nil {
		t.Fatal(err)
	}

	p, err := NewWithPatchDir(dir)
	if err != nil {
		t.Fatalf("NewWithPatchDir failed: %v", err)
	}

	// 验证自定义组、自定义来源别名、keep 原子短语、replace 预处理
	m1 := p.Parse("[奇葩前缀][我的测试字幕组] 神秘★番剧☆名称 - 05 [MyStream-HD 1080p]")
	if m1.Group() != "我的测试字幕组" {
		t.Errorf("Group = %q, want 我的测试字幕组", m1.Group())
	}
	if m1.Title != "神秘★番剧☆名称" {
		t.Errorf("Title = %q, want 神秘★番剧☆名称", m1.Title)
	}
	if m1.Source != "MyStream" {
		t.Errorf("Source = %q, want MyStream", m1.Source)
	}
	if m1.Episode != 5 || m1.Resolution != "1080p" {
		t.Errorf("Ep/Res = %d/%q, want 5/1080p", m1.Episode, m1.Resolution)
	}

	// 验证按文件名顺序加载（02_override.toml 覆盖 01_custom.toml）
	m2 := p.Parse("神仙野生标题 12 1080p")
	if m2.Title != "最终修正标题" || m2.TitleZH != "最终修正标题" || m2.Season != 3 || m2.Episode != 12 {
		t.Errorf("override failed: %+v", m2)
	}

	// 验证默认内置规则依然有效（叠加而非清空）
	m3 := p.Parse("[LoliHouse] 2.5次元的诱惑 / 2.5-jigen no Ririsa - 01 [WebRip 1080p]")
	if m3.Group() != "LoliHouse" || m3.Title != "2.5次元的诱惑" {
		t.Errorf("default rules broken after patch merge: %+v", m3)
	}
}

func TestLoadRulesDirErrors(t *testing.T) {
	if _, err := LoadRulesDir(filepath.Join(t.TempDir(), "not-exists")); err == nil {
		t.Error("expected error for non-existent dir")
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "broken.toml"), []byte("invalid = [toml"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRulesDir(dir); err == nil {
		t.Error("expected error for invalid toml syntax")
	}

	// 严格模式：未知 TOML 键名必须直接报错
	dirUnknown := t.TempDir()
	if err := os.WriteFile(filepath.Join(dirUnknown, "typo.toml"), []byte("[group]\nvaluez = [\"Oops\"]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRulesDir(dirUnknown); err == nil {
		t.Error("expected error for unknown toml key")
	}
}
