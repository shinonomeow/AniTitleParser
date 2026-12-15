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

[[pattern]]
id      = "base_ep"
regex   = 'EP(?P<episode>\d+)'
extract = true

[[rule]]
id         = "group_a"
match      = ["GroupA", "组A"]
separators = [" :: "]
[[rule.pattern]]
regex   = '第(?P<episode>\d+)回'
extract = true

[[rule]]
id    = "show_x"
match = ["ShowX"]
[rule.lexicon.source]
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
[[pattern]]
id    = "ep_abs"
regex = '(?P<episode>\d+)\(\d+\)'

[[rule]]
match = ["SpecialShow"]
[[rule.pattern]]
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
