package anititleparser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustNew(tb testing.TB, opts ...Option) *Parser {
	tb.Helper()
	p, err := New(opts...)
	if err != nil {
		tb.Fatalf("New: %v", err)
	}
	return p
}

func inline(content string) Option {
	return WithRulesReader("inline", strings.NewReader(content))
}

func writeRule(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 规则目录：递归加载、按路径顺序叠加，非 toml 文件忽略
func TestUserRulesDir(t *testing.T) {
	dir := t.TempDir()
	writeRule(t, dir, "common.toml", `
[lexicon.source]
MyStream = ["mystream-hd"]
`)
	writeRule(t, dir, "groups/mine.toml", `
[[group]]
name    = "我的测试字幕组"
pattern = [{ regex = '第(?P<episode>\d+)回' }]
`)
	writeRule(t, dir, "README.txt", "not toml")

	p := mustNew(t, WithRulesDir(dir))
	m := p.Parse("[我的测试字幕组] 某番 第05回 [MyStream-HD 1080p]")
	if m.Group() != "我的测试字幕组" || m.Episode != 5 || m.Source != "MyStream" || m.Resolution != "1080p" {
		t.Errorf("user rules not applied: %+v", m)
	}
	// 内置规则仍然有效
	if m := p.Parse("[LoliHouse] 2.5次元的诱惑 / 2.5-jigen no Ririsa - 01 [WebRip 1080p]"); m.Title != "2.5次元的诱惑" {
		t.Errorf("builtin rules broken: %+v", m)
	}
}

func TestRemoveBuiltinEntry(t *testing.T) {
	p := mustNew(t, inline("[remove]\ncontainer = [\"MKV\"]\n"))
	if m := p.Parse("[ANi] 某番 - 01 [1080p][MKV]"); m.Container == "MKV" {
		t.Errorf("MKV should be removed, got %+v", m)
	}
}

// 字幕组集数规则只对该组生效
func TestGroupPattern(t *testing.T) {
	p := mustNew(t)
	m := p.Parse("[银色子弹字幕组][名侦探柯南][数码重映第829集 不可思议的少年][TVRIP][简日双语MP4][1080P]")
	if m.Episode != 829 {
		t.Errorf("Episode = %d, want 829", m.Episode)
	}
	if m := p.Parse("[其他组][名侦探柯南][数码重映第829集][1080P]"); m.Episode == 829 {
		t.Errorf("group pattern leaked to other group: %+v", m)
	}
}

// 字幕组分隔符：切开词元，并把标题按语种分段
func TestGroupSeparators(t *testing.T) {
	p := mustNew(t, inline(`
[[group]]
name       = "测试组"
separators = [" :: "]
`))
	m := p.Parse("[测试组] 某番 :: Some Anime - 07 [1080P]")
	if m.TitleZH != "某番" || m.TitleEN != "Some Anime" || m.Episode != 7 {
		t.Errorf("separator not applied: %+v", m)
	}
	if m := p.Parse("[别的组] 某番 :: Some Anime - 07 [1080P]"); m.TitleEN == "Some Anime" {
		t.Errorf("group separator leaked to other group: %+v", m)
	}
}

func TestRulesErrors(t *testing.T) {
	cases := map[string]string{
		"syntax":         "invalid = [toml",
		"unknown key":    "[noise]\nexactt = [\"x\"]\n",
		"unknown field":  "[lexicon.codec]\nHEVC = []\n",
		"entry not list": "[lexicon.video]\nHEVC = { forms = [\"x\"] }\n",
		"combo field":    "[lexicon.combo]\nx = { codec = [\"HEVC\"] }\n",
		"remove field":   "[remove]\ncodec = [\"HEVC\"]\n",
		"group no name":  "[[group]]\nforms = [\"x\"]\n",
		"group keep":     "[[group]]\nname = \"x\"\nkeep = [\"y\"]\n",
		"tagged unknown": "[lexicon]\ntagged = [\"not-a-word\"]\n",
		"glued unknown":  "[lexicon]\nglued = [\"not-a-word\"]\n",
		"unknown group":  "[[pattern]]\nregex = '(?P<ep>\\d+)'\n",
		"bad regex":      "[[pattern]]\nregex = '(?P<episode>\\d+'\n",
		"no kind":        "[[pattern]]\nregex = 'abc'\n",
		"bad kind":       "[[pattern]]\nregex = '(?P<episode>\\d+)'\nkind = 'chapter'\n",
	}
	for name, content := range cases {
		if _, err := New(WithRulesReader(name, strings.NewReader(content))); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	if _, err := New(WithRulesDir(filepath.Join(t.TempDir(), "not-exists"))); err == nil {
		t.Error("expected error for non-existent dir")
	}
}
