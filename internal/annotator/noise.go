package annotator

import (
	"strings"
	"unicode/utf8"

	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// NoiseAnnotator 识别块级与词元级噪声、文件大小、CRC32、月份新番标签
type NoiseAnnotator struct{}

func (NoiseAnnotator) Annotate(doc *lexer.Document, rules *ruleset.Compiled, _ *CandidateBag) {
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Role == lexer.RoleAlias {
			continue
		}
		if b.Enclosed() {
			if rules.IsNoiseBlock(b.Raw) || IsMonthBroadcastTag(b.Raw) {
				doc.MarkBlock(bi, lexer.RoleNoise, ruleset.KindNoise, lexer.ConfStrong, "noise_block")
				continue
			}
			if isFileSizeBlock(doc.Tokens[b.TokStart:b.TokEnd]) {
				doc.MarkBlock(bi, lexer.RoleNoise, ruleset.KindNoise, lexer.ConfExplicit, "file_size")
				continue
			}
			if b.TokenCount() == 1 && isCRC32(doc.Tokens[b.TokStart].Text) {
				doc.MarkBlock(bi, lexer.RoleNoise, ruleset.KindNoise, lexer.ConfExplicit, "crc32")
				continue
			}
		}

		for ti := b.TokStart; ti < b.TokEnd; ti++ {
			tok := &doc.Tokens[ti]
			if tok.Kind != ruleset.KindUnknown || tok.Protected {
				continue
			}
			if rules.IsNoiseText(tok.Text) || IsMonthBroadcastTag(tok.Text) {
				doc.SetToken(ti, ruleset.KindNoise, lexer.ConfStrong, "noise_token")
			}
		}
	}
}

// IsMonthBroadcastTag 判断是否为季番/月番放送标签（如 4月新番、2024年10月、春季新番）
func IsMonthBroadcastTag(s string) bool {
	if len(s) >= 7 && lexer.IsASCIIDigit(s[0]) && lexer.IsASCIIDigit(s[1]) && lexer.IsASCIIDigit(s[2]) && lexer.IsASCIIDigit(s[3]) &&
		strings.HasPrefix(s[4:], "年") && strings.Contains(s[4+len("年"):], "月") {
		return true
	}
	idx := strings.Index(s, "月")
	if idx <= 0 {
		return strings.HasSuffix(s, "季新番") && utf8.RuneCountInString(s) <= 5
	}
	prefix := s[:idx]
	suffix := s[idx+len("月"):]
	validPre := false
	if n, ok := lexer.ParseUint(prefix); ok && n >= 1 && n <= 12 {
		validPre = true
	} else if prefix == "一" || prefix == "四" || prefix == "七" || prefix == "十" ||
		prefix == "春" || prefix == "夏" || prefix == "秋" || prefix == "冬" {
		validPre = true
	}
	if !validPre {
		return false
	}
	return suffix == "" || strings.HasPrefix(suffix, "新番") || strings.HasPrefix(suffix, "短剧") || strings.HasPrefix(suffix, "番剧")
}

var sizeUnits = [...]string{"mib", "gib", "kib", "mb", "gb", "kb"}

func isFileSizeBlock(tokens []lexer.Token) bool {
	if len(tokens) == 2 && IsNumberOrDecimal(tokens[0].Text) && isSizeUnit(tokens[1].Text) {
		return true
	}
	if len(tokens) == 1 {
		s := tokens[0].Text
		for _, unit := range sizeUnits {
			if len(s) > len(unit) && lexer.HasSuffixFoldASCII(s, unit) && IsNumberOrDecimal(s[:len(s)-len(unit)]) {
				return true
			}
		}
	}
	return false
}

func isSizeUnit(s string) bool {
	for _, unit := range sizeUnits {
		if lexer.EqualFoldASCII(s, unit) {
			return true
		}
	}
	return false
}

// IsNumberOrDecimal 判断是否为纯数字或简单小数
func IsNumberOrDecimal(s string) bool {
	if len(s) == 0 {
		return false
	}
	dots, digits := 0, 0
	for i := 0; i < len(s); i++ {
		if lexer.IsASCIIDigit(s[i]) {
			digits++
		} else if s[i] == '.' && dots == 0 && i > 0 && i < len(s)-1 {
			dots++
		} else {
			return false
		}
	}
	return digits > 0
}

func isCRC32(s string) bool {
	if len(s) != 8 {
		return false
	}
	hasDigit, hasLetter := false, false
	for i := 0; i < 8; i++ {
		if !lexer.IsASCIIHex(s[i]) {
			return false
		}
		if lexer.IsASCIIDigit(s[i]) {
			hasDigit = true
		} else {
			hasLetter = true
		}
	}
	return hasDigit && hasLetter
}
