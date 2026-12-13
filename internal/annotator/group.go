package annotator

import (
	"strings"

	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// GroupAnnotator 识别前缀位置的已知字幕组、联合字幕组与带组后缀的方括号块
type GroupAnnotator struct{}

func (GroupAnnotator) Annotate(doc *lexer.Document, rules *ruleset.Compiled, bag *CandidateBag) {
	for bi := 0; bi < len(doc.Blocks) && bi <= 2; bi++ {
		b := &doc.Blocks[bi]
		if b.Role != lexer.RoleUnknown || b.Bracket != lexer.BracketSquare {
			continue
		}
		if canon, ok := rules.LookupGroup(b.Raw); ok {
			doc.MarkBlock(bi, lexer.RoleGroup, ruleset.KindGroup, lexer.ConfExplicit, "known_group")
			bag.Groups = append(bag.Groups, GroupCandidate{
				Values:   []string{canon},
				BlockIdx: bi,
				TokIdx:   b.TokStart,
				Conf:     lexer.ConfExplicit,
				Reason:   "known_group",
			})
			continue
		}

		if strings.IndexByte(b.Raw, '&') >= 0 {
			if groups, ok := matchJointGroup(b.Raw, rules); ok {
				doc.MarkBlock(bi, lexer.RoleGroup, ruleset.KindGroup, lexer.ConfExplicit, "joint_group")
				bag.Groups = append(bag.Groups, GroupCandidate{
					Values:   groups,
					BlockIdx: bi,
					TokIdx:   b.TokStart,
					Conf:     lexer.ConfExplicit,
					Reason:   "joint_group",
				})
				continue
			}
		}

		if rules.HasGroupSuffix(b.Raw) && !rules.IsNoiseBlock(b.Raw) {
			doc.MarkBlock(bi, lexer.RoleGroup, ruleset.KindGroup, lexer.ConfStrong, "group_suffix")
			bag.Groups = append(bag.Groups, GroupCandidate{
				Values:   []string{b.Raw},
				BlockIdx: bi,
				TokIdx:   b.TokStart,
				Conf:     lexer.ConfStrong,
				Reason:   "group_suffix",
			})
		}
	}
}

func matchJointGroup(raw string, rules *ruleset.Compiled) ([]string, bool) {
	parts := strings.Split(raw, "&")
	matchedKnown := 0
	for _, part := range parts {
		tr := strings.TrimSpace(part)
		if tr == "" {
			return nil, false
		}
		if _, ok := rules.LookupGroup(tr); ok {
			matchedKnown++
		} else if !rules.HasGroupSuffix(tr) {
			if _, isDict := rules.LookupDict(tr); isDict {
				return nil, false
			}
		}
	}
	if matchedKnown == 0 {
		return nil, false
	}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		tr := strings.TrimSpace(part)
		if canon, ok := rules.LookupGroup(tr); ok {
			out = append(out, canon)
		} else {
			out = append(out, tr)
		}
	}
	return out, true
}
