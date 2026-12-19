package anititleparser

import (
	"unicode/utf8"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

type bracketKind uint8

const (
	bracketNone   bracketKind = iota // 括号外裸文本
	bracketSquare                    // [] 或 【】
	bracketParen                     // () 或 （）
	bracketBrace                     // {}
)

func (b bracketKind) String() string {
	switch b {
	case bracketSquare:
		return "square"
	case bracketParen:
		return "paren"
	case bracketBrace:
		return "brace"
	default:
		return "plain"
	}
}

type blockRole uint8

const (
	roleUnknown blockRole = iota
	roleGroup
	roleTitle
	roleEpisode
	roleTech
	roleAlias
	roleNoise
)

func (r blockRole) String() string {
	switch r {
	case roleGroup:
		return "group"
	case roleTitle:
		return "title"
	case roleEpisode:
		return "episode"
	case roleTech:
		return "tech"
	case roleAlias:
		return "alias"
	case roleNoise:
		return "noise"
	default:
		return "unknown"
	}
}

type delimKind uint8

const (
	delimNone delimKind = iota
	delimSep            // 标题分段分隔符（/ | ~ 等）
	delimDash           // 独立连字符（" - "）
)

type confidence uint8

const (
	confNone       confidence = iota
	confWeak                  // 位置兜底组名、无标记纯数字集数
	confContextual            // 锚点后激活的括号外 weak 词
	confStrong                // 词典词、明确季/集正则
	confExplicit              // 扩展名容器、SxxExx、已知字幕组
)

func (c confidence) String() string {
	switch c {
	case confWeak:
		return "weak"
	case confContextual:
		return "contextual"
	case confStrong:
		return "strong"
	case confExplicit:
		return "explicit"
	default:
		return "none"
	}
}

type block struct {
	raw      string
	start    int
	end      int
	bracket  bracketKind
	tokStart int
	tokEnd   int
	role     blockRole
}

func (b block) enclosed() bool  { return b.bracket != bracketNone }
func (b block) tokenCount() int { return b.tokEnd - b.tokStart }

type token struct {
	text      string
	start     int
	end       int
	blockIdx  int
	delimPrev delimKind
	kind      ruleset.TokenKind
	conf      confidence
	reason    string
}

type document struct {
	raw     string
	cleaned string
	blocks  []block
	tokens  []token
}

func newDocument(raw, cleaned string) *document {
	return &document{raw: raw, cleaned: cleaned}
}

func (d *document) blockTexts() []string {
	out := make([]string, len(d.blocks))
	for i := range d.blocks {
		out[i] = d.blocks[i].raw
	}
	return out
}

func (d *document) setToken(ti int, kind ruleset.TokenKind, conf confidence, reason string) {
	tok := &d.tokens[ti]
	tok.kind = kind
	tok.conf = conf
	tok.reason = reason
}

func (d *document) markBlock(bi int, role blockRole, kind ruleset.TokenKind, conf confidence, reason string) {
	b := &d.blocks[bi]
	b.role = role
	for ti := b.tokStart; ti < b.tokEnd; ti++ {
		d.setToken(ti, kind, conf, reason)
	}
}

func (d *document) blockHasUnknown(bi int) bool {
	b := &d.blocks[bi]
	for ti := b.tokStart; ti < b.tokEnd; ti++ {
		if d.tokens[ti].kind == ruleset.KindUnknown {
			return true
		}
	}
	return false
}

func (d *document) blockAllKnown(bi int) bool {
	b := &d.blocks[bi]
	if b.tokEnd <= b.tokStart {
		return false
	}
	for ti := b.tokStart; ti < b.tokEnd; ti++ {
		if d.tokens[ti].kind == ruleset.KindUnknown {
			return false
		}
	}
	return true
}

func (d *document) buildTrace(anchorTokIdx int) *Trace {
	tr := &Trace{
		Raw:          d.raw,
		Cleaned:      d.cleaned,
		AnchorTokIdx: anchorTokIdx,
		Blocks:       make([]BlockTrace, len(d.blocks)),
	}
	for bi, b := range d.blocks {
		bt := BlockTrace{
			Index:   bi,
			Raw:     b.raw,
			Bracket: b.bracket.String(),
			Role:    b.role.String(),
			Tokens:  make([]TokenTrace, 0, b.tokenCount()),
		}
		for ti := b.tokStart; ti < b.tokEnd; ti++ {
			tok := d.tokens[ti]
			bt.Tokens = append(bt.Tokens, TokenTrace{
				Index:      ti,
				Text:       tok.text,
				Kind:       tok.kind.String(),
				Confidence: tok.conf.String(),
				Reason:     tok.reason,
			})
		}
		tr.Blocks[bi] = bt
	}
	return tr
}

// --- 字符与文字脚本工具 ---

type scriptKind uint8

const (
	scriptNeutral scriptKind = iota
	scriptCJK
	scriptJP
	scriptLatin
)

func classifyLanguage(s string) scriptKind {
	var han, kana, latin int
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			if isASCIILetter(b) {
				latin++
			}
			i++
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		switch {
		case (r >= 0x3040 && r <= 0x309F) || (r >= 0x30A0 && r <= 0x30FF):
			kana++
		case (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF):
			han++
		}
		i += sz
	}
	switch {
	case kana >= 1:
		return scriptJP
	case han >= 2 || (han >= 1 && latin == 0):
		return scriptCJK
	case latin >= 2:
		return scriptLatin
	case han == 1:
		return scriptCJK
	case latin == 1:
		return scriptLatin
	default:
		return scriptNeutral
	}
}

func trimTitlePunct(s string) string {
	for len(s) > 0 {
		b := s[0]
		if isTrimASCII(b) {
			s = s[1:]
			continue
		}
		if b == '-' && (len(s) == 1 || s[1] == ' ' || s[1] == '\t') {
			s = s[1:]
			continue
		}
		if b >= utf8.RuneSelf {
			r, sz := utf8.DecodeRuneInString(s)
			if isTrimRune(r) {
				s = s[sz:]
				continue
			}
		}
		break
	}
	for len(s) > 0 {
		b := s[len(s)-1]
		if isTrimASCII(b) {
			s = s[:len(s)-1]
			continue
		}
		if b == '-' && (len(s) == 1 || s[len(s)-2] == ' ' || s[len(s)-2] == '\t') {
			s = s[:len(s)-1]
			continue
		}
		if b >= utf8.RuneSelf {
			r, sz := utf8.DecodeLastRuneInString(s)
			if isTrimRune(r) {
				s = s[:len(s)-sz]
				continue
			}
		}
		break
	}
	return s
}

func isTrimASCII(b byte) bool {
	switch b {
	case ' ', '\t', '/', '|', '\\', '~', '_', '+':
		return true
	default:
		return false
	}
}

func isTrimRune(r rune) bool {
	switch r {
	case '／', '｜', '❘', '⯎', '★', '　':
		return true
	default:
		return false
	}
}

func isASCIILetter(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') }
func isASCIIDigit(b byte) bool  { return b >= '0' && b <= '9' }
func isASCIIAlnum(b byte) bool  { return isASCIILetter(b) || isASCIIDigit(b) }

func parseUint(s string) (int, bool) {
	if len(s) == 0 || len(s) > 9 {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if !isASCIIDigit(s[i]) {
			return 0, false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n, true
}
