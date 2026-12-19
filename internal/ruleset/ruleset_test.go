package ruleset

import (
	"fmt"
	"testing"
)

func mustRuleset(t *testing.T, tomlData string) *Ruleset {
	t.Helper()
	cfg, err := Load([]Source{{Name: "test.toml", Data: tomlData}})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	rs, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return rs
}

func TestSelectNoRulesReturnsBase(t *testing.T) {
	rs := mustRuleset(t, `
separators = ["/"]
`)
	if got := rs.Select([]string{"LoliHouse", "1080p"}); got != rs.Base() {
		t.Fatalf("expected base compiled view when no conditional rules defined")
	}
}

func TestSelectSingleMultiAndJointBlocks(t *testing.T) {
	rs := mustRuleset(t, `
separators = ["/"]

[[episode]]
id    = "base_ep"
regex = 'EP(?P<episode>\d+)'
exact = true

[[rule]]
id         = "group_a"
match      = ["GroupA", "组A"]
separators = [" :: "]
[[rule.episode]]
regex = '第(?P<episode>\d+)回'
exact = true

[[rule]]
id    = "show_x"
match = ["ShowX"]
[rule.source]
CustomSrc = ["custom-src"]
`)

	// 未命中时直接返回 base
	if got := rs.Select([]string{"OtherGroup", "OtherShow"}); got != rs.Base() {
		t.Fatalf("expected base when no block matches")
	}

	// 单命中 + 缓存命中（两次返回同一指针）
	c1 := rs.Select([]string{"GroupA", "Some Title"})
	c2 := rs.Select([]string{"组a", "Another Title"})
	if c1 == rs.Base() {
		t.Fatalf("expected overlaid view for GroupA")
	}
	if c1 != c2 {
		t.Fatalf("expected cached compiled view for same rule index")
	}
	if len(c1.Patterns()) != 2 || c1.Patterns()[0].Source != `第(?P<episode>\d+)回` {
		t.Fatalf("expected overlay pattern prepended ahead of base pattern, got %+v", c1.Patterns())
	}
	if !containsFold(c1.Separators(), " :: ") {
		t.Fatalf("expected overlay separator ' :: ', got %v", c1.Separators())
	}

	// 联合块（&）+ 非首块多命中叠加
	cBoth := rs.Select([]string{"搬运", "Other&GroupA", "1080p", "ShowX"})
	if cBoth == rs.Base() || cBoth == c1 {
		t.Fatalf("expected combined view for GroupA + ShowX")
	}
	if !containsFold(cBoth.Separators(), " :: ") {
		t.Fatalf("missing separator from group_a")
	}
	if e, ok := cBoth.LookupDict("custom-src"); !ok || e.Kind != KindSource {
		t.Fatalf("missing lexicon entry from show_x")
	}
}

func TestSelectDisableBasePattern(t *testing.T) {
	rs := mustRuleset(t, `
[[episode]]
id    = "ep_abs"
regex = '(?P<episode>\d+)\(\d+\)'

[[rule]]
match = ["SpecialShow"]
[[rule.episode]]
id      = "ep_abs"
disable = true
`)
	if len(rs.Base().Patterns()) != 1 {
		t.Fatalf("expected 1 base pattern")
	}
	c := rs.Select([]string{"SpecialShow"})
	if len(c.Patterns()) != 0 {
		t.Fatalf("expected ep_abs disabled in overlay, got %d patterns", len(c.Patterns()))
	}
}

func TestSelectMoreThan64Rules(t *testing.T) {
	var src string
	for i := 0; i < 70; i++ {
		src += fmt.Sprintf("[[rule]]\nmatch = [\"M%d\"]\nseparators = [\"SEP%d\"]\n\n", i, i)
	}
	rs := mustRuleset(t, src)
	c := rs.Select([]string{"M2", "M68"})
	if !containsFold(c.Separators(), "SEP2") || !containsFold(c.Separators(), "SEP68") {
		t.Fatalf("expected both SEP2 and SEP68, got %v", c.Separators())
	}
	if c2 := rs.Select([]string{"M68", "M2"}); c2 != c {
		t.Fatalf("expected order-independent cache hit for >64 rules")
	}
}

func TestLexiconDefaultWeakOptInExact(t *testing.T) {
	rs := mustRuleset(t, `
[source]
TS      = []
Custom  = ["cst"]
Netflix = { exact = ["Netflix"], weak = ["nf"] }
WEBDL   = { exact = ["web-dl"] }
AniOne  = { exact = true, weak = ["ao"] }
`)
	c := rs.Base()
	check := func(form string, wantExact bool) {
		t.Helper()
		e, ok := c.LookupDict(form)
		if !ok {
			t.Fatalf("expected dict entry for %q", form)
		}
		gotExact := !e.StrictContext
		if gotExact != wantExact {
			t.Fatalf("%q: exact=%v, want %v", form, gotExact, wantExact)
		}
	}
	check("ts", false)
	check("custom", false)
	check("cst", false)
	check("netflix", true)
	check("nf", false)
	check("webdl", false)
	check("web-dl", true)
	check("anione", true)
	check("ao", false)
}

func TestPatternPriorityOrder(t *testing.T) {
	rs := mustRuleset(t, `
[[version]]
id    = "v"
regex = 'v(?P<version>\d)'
exact = true

[[season]]
id    = "s"
regex = 'S(?P<season>\d{1,2})'
exact = true

[[episode]]
id    = "sxe"
regex = 'S(?P<season>\d{1,2})E(?P<episode>\d+)'
exact = true

[[collection]]
id    = "sr"
regex = 'S\d{1,2}[-~]S?\d{1,2}'
exact = true

[[year]]
id    = "yr"
regex = '(?P<year>\d{4})'

[[date]]
id    = "dt"
regex = '(?P<year>\d{4})\.(?P<month>\d{2})\.(?P<day>\d{2})'
`)
	got := rs.Base().Patterns()
	want := []TokenKind{KindCollection, KindEpisode, KindSeason, KindVersion, KindDate, KindYear}
	if len(got) != len(want) {
		t.Fatalf("got %d patterns, want %d", len(got), len(want))
	}
	for i, k := range want {
		if got[i].Kind != k {
			t.Fatalf("pattern[%d].Kind = %v, want %v", i, got[i].Kind, k)
		}
	}
	// 校验日期与年份槽位边界（1950..2099 / 1..12 / 1..31）
	if _, ok := got[4].Match("2026.12.25"); !ok {
		t.Fatal("expected valid date 2026.12.25")
	}
	if _, ok := got[4].Match("2026.13.25"); ok {
		t.Fatal("expected invalid month 13 rejected")
	}
	if _, ok := got[5].Match("1080"); ok {
		t.Fatal("expected 1080 rejected as year")
	}
}

func TestMatchContainsRegexReplaceAndSet(t *testing.T) {
	rs := mustRuleset(t, `
[[rule]]
id       = "revo"
contains = ["用【循环利息】"]
replace  = [{ from = "【循环利息】", to = "「循环利息」" }]
set      = { title_zh = "用【循环利息】强制收回借出的魔力" }

[[rule]]
id    = "scoped"
match = ["ANi"]
regex = '碧蓝之海\s+2'
[rule.set]
title_zh = "GRAND BLUE 碧蓝之海"
season   = 2
`)

	// 仅 set / replace 的规则无需重编译词表视图，直接复用 base
	c, matched := rs.Match("[LoliHouse] 用【循环利息】强制收回借出的魔力 - 09", []string{"LoliHouse"})
	if c != rs.Base() {
		t.Fatalf("expected base view reused when rule has no RuleSpec overlay")
	}
	if len(matched) != 1 || matched[0].Set.TitleZH == nil || *matched[0].Set.TitleZH != "用【循环利息】强制收回借出的魔力" {
		t.Fatalf("unexpected matched rules: %+v", matched)
	}
	if replaced, changed := ApplyReplaces("用【循环利息】强制收回", matched); !changed || replaced != "用「循环利息」强制收回" {
		t.Fatalf("unexpected replace result: %q (changed=%v)", replaced, changed)
	}

	// match + regex 同时指定时取交集
	if cNoGroup, mNoGroup := rs.Match("[LoliHouse] GRAND BLUE 碧蓝之海 2 - 04", []string{"LoliHouse"}); cNoGroup != rs.Base() || len(mNoGroup) != 0 {
		t.Fatalf("scoped rule should require match=[ANi], got %+v", mNoGroup)
	}
	if cHit, mHit := rs.Match("[ANi] GRAND BLUE 碧蓝之海 2 - 04", []string{"ANi"}); cHit != rs.Base() || len(mHit) != 1 || *mHit[0].Set.Season != 2 {
		t.Fatalf("expected scoped rule to match ANi + 碧蓝之海 2, got %+v", mHit)
	}
}
