package annotator

import (
	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// NoiseAnnotator 按 [noise] 规则标注块级与词元级噪声（放送季、文件大小等写在 noise.regex 里）
type NoiseAnnotator struct{}

func (NoiseAnnotator) Annotate(doc *lexer.Document, rules *ruleset.Compiled, _ *CandidateBag) {
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Role == lexer.RoleAlias {
			continue
		}
		if b.Enclosed() && rules.IsNoiseBlock(b.Raw) {
			doc.MarkBlock(bi, lexer.RoleNoise, ruleset.KindNoise, lexer.ConfStrong, "noise_block")
			continue
		}
		for ti := b.TokStart; ti < b.TokEnd; ti++ {
			tok := &doc.Tokens[ti]
			if tok.Kind == ruleset.KindUnknown && rules.IsNoiseText(tok.Text) {
				doc.SetToken(ti, ruleset.KindNoise, lexer.ConfStrong, "noise_token")
			}
		}
	}
}
