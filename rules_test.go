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
[source]
MyStream = ["mystream-hd"]
`)
	writeRule(t, dir, "groups/mine.toml", `
[[group]]
name = "我的测试字幕组"

[[rule]]
match = ["我的测试字幕组"]
[[rule.episode]]
regex = '第(?P<episode>\d+)回'
exact = true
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

// 条件规则分隔符：命中识别词时才叠加生效，不影响其他标题
func TestGroupSeparators(t *testing.T) {
	p := mustNew(t, inline(`
[[group]]
name = "测试组"

[[rule]]
match      = ["测试组"]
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

// 演示核心不打特殊补丁的疑难番名，如何通过简单的自定义规则精准补充
func TestCustomRulesForProblematicTitles(t *testing.T) {
	p := mustNew(t, inline(`
# 1. 标题内含方头括号 【...】：用 replace 或 set 一步修复，保留每集集数动态提取
[[rule]]
contains = ["用【循环利息】强制收回借出的魔力"]
replace  = [{ from = "【循环利息】", to = "「循环利息」" }]
set      = { title_zh = "用【循环利息】强制收回借出的魔力" }

# 2. 裸数字季号（如 "碧蓝之海 2 - 04"）：用 contains + set 固定标题与季数
[[rule]]
contains = ["GRAND BLUE 碧蓝之海 2"]
[rule.set]
title_zh = "GRAND BLUE 碧蓝之海"
season   = 2

# 3. 多方括号双语排版（如 [GM-Team][国漫][中文名 第2季][English Name Ⅱ]）：用正则 replace 合并双语块
[[rule]]
match   = ["GM-Team"]
replace = [{ regex = '\[国漫\]\[([^\[\]]+)\]\[([^\[\]]+)\]', to = '[国漫][$1 / $2]' }]
[[rule.season]]
regex = '(?P<season>[ⅡⅢⅣⅤⅥⅦⅧⅨⅩ])'
exact = true

# 4. 番名本身包含媒体词冲突（如某番含 "Remux"）：局部移除词条
[[rule]]
contains = ["Remux少女"]
[rule.remove]
tags = ["Remux"]
`))

	// 1) 标题含 【...】 且英文名与集数正常提取
	m1 := p.Parse("[LoliHouse] 用【循环利息】强制收回借出的魔力 / Kashita Maryoku wa Revo Barai de Kyousei Choushuu - 09 [WebRip 1080p HEVC-10bit AAC][简繁内封字幕]")
	if m1.Title != "用【循环利息】强制收回借出的魔力" ||
		m1.TitleEN != "Kashita Maryoku wa Revo Barai de Kyousei Choushuu" ||
		m1.Episode != 9 || m1.Group() != "LoliHouse" {
		t.Errorf("inline bracket rule failed: %+v", m1)
	}

	// 2) 裸数字季号自动固定 Season=2，且不同集数动态识别
	for _, tc := range []struct {
		raw    string
		wantEp int
	}{
		{"[ANi] Grand Blue Dreaming /  GRAND BLUE 碧蓝之海 2 - 04 [1080P][Baha][WEB-DL][AAC AVC][CHT][MP4]", 4},
		{"[ANi] Grand Blue Dreaming /  GRAND BLUE 碧蓝之海 2 - 05 [1080P][Baha][WEB-DL][AAC AVC][CHT][MP4]", 5},
	} {
		m := p.Parse(tc.raw)
		if m.Title != "GRAND BLUE 碧蓝之海" || m.TitleEN != "Grand Blue Dreaming" || m.Season != 2 || m.Episode != tc.wantEp {
			t.Errorf("bare season rule failed for %q: %+v", tc.raw, m)
		}
	}

	// 3) GM-Team 多方括号双语 + Unicode 罗马数字季数
	m3 := p.Parse("[GM-Team][国漫][逆天邪神 第2季][Against the Gods Ⅱ][2026][30-35][HEVC][GB][4K]")
	if m3.Group() != "GM-Team" || m3.TitleZH != "逆天邪神" || m3.TitleEN != "Against the Gods" ||
		m3.Season != 2 || !m3.Collection || m3.EpisodeStart != 30 || m3.EpisodeEnd != 35 {
		t.Errorf("GM-Team multi-bracket rule failed: %+v", m3)
	}

	// 4) 局部移除冲突词条后不误伤番名，其他番仍可识别 Remux
	m4 := p.Parse("[LoliHouse] Remux少女 - 03 [1080p]")
	if m4.Title != "Remux少女" || m4.Episode != 3 || len(m4.Tags) != 0 {
		t.Errorf("scoped remove rule failed: %+v", m4)
	}
	if mOther := p.Parse("[LoliHouse] 某番 - 01 [BDRip 1080p Remux]"); len(mOther.Tags) != 1 || mOther.Tags[0] != "Remux" {
		t.Errorf("scoped remove leaked globally: %+v", mOther)
	}
}

func TestCustomRulesFolder(t *testing.T) {
	p := mustNew(t, WithRulesDir("custom_rules"))

	// 1. 无分隔符的空格中英混排标题
	m1 := p.Parse("【极影字幕社】★4月新番 天国大魔境 Tengoku Daimakyou 第05话 GB 720P MP4（字幕社招人内详）")
	if m1.Title != "天国大魔境" || m1.TitleEN != "Tengoku Daimakyou" || m1.Episode != 5 {
		t.Errorf("rule 1 (space bilingual) failed: %+v", m1)
	}

	// 3. 番名本身包含【...】
	m3 := p.Parse("[LoliHouse] 用【循环利息】强制收回借出的魔力 / Kashita Maryoku wa Revo Barai de Kyousei Choushuu - 09 [WebRip 1080p HEVC-10bit AAC][简繁内封字幕]")
	if m3.Title != "用【循环利息】强制收回借出的魔力" || m3.TitleEN != "Kashita Maryoku wa Revo Barai de Kyousei Choushuu" || m3.Episode != 9 {
		t.Errorf("rule 3 (inline bracket) failed: %+v", m3)
	}

	// 5. 欧美 BT 纯点号分隔与尾部 -GROUP
	m5 := p.Parse("Sousou.no.Frieren.S01E28.1080p.WEB-DL.AAC.H.264-VARYG.mkv")
	if m5.Group() != "VARYG" || m5.Title != "Sousou no Frieren" || m5.Season != 1 || m5.Episode != 28 ||
		m5.Resolution != "1080p" || m5.Source != "WEB-DL" || m5.Container != "MKV" {
		t.Errorf("rule 5 (BT dot scene) failed: %+v", m5)
	}

	// 6. 多语分段每段重复裸集数
	m6 := p.Parse("[搬运][Erai-raws] 罗梅莉亚战记 09|ロメリア戦记 09❘Romelia War Chronicle 09(1080P 繁简中字 多国字幕)")
	if m6.Title != "罗梅莉亚战记" || m6.TitleJP != "ロメリア戦记" || m6.TitleEN != "Romelia War Chronicle" || m6.Episode != 9 {
		t.Errorf("rule 6 (pipe repeated episode) failed: %+v", m6)
	}
}

func TestRulesErrors(t *testing.T) {
	cases := map[string]string{
		"syntax":             "invalid = [toml",
		"unknown key":        "[noise]\nexactt = [\"x\"]\n",
		"unknown field":      "[codec]\nHEVC = []\n",
		"entry bad key":      "[video]\nHEVC = { forms = [\"x\"] }\n",
		"entry bad type":     "[video]\nHEVC = { weak = 123 }\n",
		"combo field":        "[combo]\nx = { codec = [\"HEVC\"] }\n",
		"remove field":       "[remove]\ncodec = [\"HEVC\"]\n",
		"group no name":      "[[group]]\nforms = [\"x\"]\n",
		"group episode":      "[[group]]\nname = \"x\"\nepisode = ['第(\\d+)回']\n",
		"group keep":         "[[group]]\nname = \"x\"\nkeep = [\"y\"]\n",
		"rule no match":      "[[rule]]\nseparators = [\" :: \"]\n",
		"rule empty term":    "[[rule]]\nmatch = [\" \"]\nseparators = [\" :: \"]\n",
		"rule empty contain": "[[rule]]\ncontains = [\"\"]\n",
		"rule empty regex":   "[[rule]]\nregex = \"   \"\n",
		"rule bad cond re":   "[[rule]]\nregex = \"([unclosed\"\n",
		"replace empty":      "[[rule]]\nmatch = [\"x\"]\nreplace = [{ to = \"y\" }]\n",
		"replace both":       "[[rule]]\nmatch = [\"x\"]\nreplace = [{ from = \"a\", regex = \"b\", to = \"c\" }]\n",
		"replace bad regex":  "[[rule]]\nmatch = [\"x\"]\nreplace = [{ regex = \"([bad\", to = \"c\" }]\n",
		"set unknown field":  "[[rule]]\nmatch = [\"x\"]\n[rule.set]\nunknown = \"y\"\n",
		"rule bad remove":    "[[rule]]\nmatch = [\"x\"]\n[rule.remove]\ncodec = [\"HEVC\"]\n",
		"rule bad regex":     "[[rule]]\nmatch = [\"x\"]\n[[rule.episode]]\nregex = '(?P<episode>\\d+'\n",
		"unknown group":      "[[episode]]\nregex = '(?P<ep>\\d+)'\n",
		"bad regex":          "[[episode]]\nregex = '(?P<episode>\\d+'\n",
		"empty regex":        "[[season]]\nregex = ''\n",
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
