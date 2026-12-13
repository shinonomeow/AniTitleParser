package annotator

import (
	"strings"
	"unicode/utf8"

	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// MediaAnnotator 负责词典查表、多段连字符复合词、中文连写复合标签、分辨率、帧率、声道、日期与年份标注
type MediaAnnotator struct{}

func (MediaAnnotator) Annotate(doc *lexer.Document, rules *ruleset.Compiled, bag *CandidateBag) {
	lastBI := len(doc.Blocks) - 1
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Role == lexer.RoleAlias || b.Role == lexer.RoleNoise || b.Role == lexer.RoleGroup {
			continue
		}

		// 1. 块级整块多词标签（如 [Multiple Subtitle]）与单 token 日期/年份
		if b.Enclosed() {
			if b.TokenCount() > 1 {
				if e, ok := rules.LookupDict(b.Raw); ok && e.Kind == ruleset.KindTag {
					doc.MarkBlock(bi, lexer.RoleTech, ruleset.KindTag, lexer.ConfStrong, "block_tag")
					bag.AddDictValues(b.TokStart, bi, e, lexer.ConfStrong, "block_tag")
					continue
				}
			}
			if b.TokenCount() == 1 && !doc.Tokens[b.TokStart].Protected {
				ti := b.TokStart
				txt := doc.Tokens[ti].Text
				if y, ok := lexer.IsReleaseDateFormat(txt); ok {
					doc.MarkBlock(bi, lexer.RoleTech, ruleset.KindDate, lexer.ConfStrong, "block_date")
					bag.Media = append(bag.Media, MediaCandidate{
						Kind:     ruleset.KindDate,
						Value:    txt,
						Year:     y,
						TokIdx:   ti,
						BlockIdx: bi,
						Conf:     lexer.ConfStrong,
						Reason:   "block_date",
					})
					continue
				}
				if y, ok := ParseYear(txt); ok {
					doc.MarkBlock(bi, lexer.RoleTech, ruleset.KindYear, lexer.ConfStrong, "block_year")
					bag.Media = append(bag.Media, MediaCandidate{
						Kind:     ruleset.KindYear,
						Year:     y,
						TokIdx:   ti,
						BlockIdx: bi,
						Conf:     lexer.ConfStrong,
						Reason:   "block_year",
					})
					continue
				}
			}
		}

		// 2. 词元级扫描
		for ti := b.TokStart; ti < b.TokEnd; ti++ {
			tok := &doc.Tokens[ti]
			if tok.Kind != ruleset.KindUnknown || tok.Protected {
				continue
			}

			txt := tok.Text
			if b.Enclosed() {
				// 括号内技术列表常见逗号分隔（如 [1080P AVC, AAC, M-SUB]），查表时剥离尾部逗号/分号而不影响标题文本
				txt = strings.TrimRight(txt, ",;")
				if txt == "" {
					continue
				}
			}

			// 音频声道（紧跟在音频编码词后的 2.0 / 5.1 / 7.1 / 1.0）
			if ti > b.TokStart && doc.Tokens[ti-1].Kind == ruleset.KindAudio && isAudioChannel(txt) {
				doc.SetToken(ti, ruleset.KindAudio, lexer.ConfStrong, "audio_channel")
				continue
			}

			// 精确词典查表
			if entry, ok := rules.LookupDict(txt); ok {
				if !entry.StrictContext || b.Enclosed() {
					doc.SetToken(ti, entry.Kind, lexer.ConfStrong, "dict")
					bag.AddDictValues(ti, bi, entry, lexer.ConfStrong, "dict")
				} else {
					// 括号外的 strictContext 词暂不标注，交由 Zoning 在主锚点之后统一激活
					bag.Contextual = append(bag.Contextual, ContextualEntry{
						TokIdx:   ti,
						BlockIdx: bi,
						Entry:    entry,
					})
				}
				continue
			}

			// 帧率（如 24fps / 60fps）
			if isFrameRate(txt) {
				doc.SetToken(ti, ruleset.KindVideo, lexer.ConfStrong, "fps")
				continue
			}

			// WxH 分辨率（如 1920x1080 / 1920X1080 / 1920×1080）
			if res, ok := ParseWxHResolution(txt); ok {
				doc.SetToken(ti, ruleset.KindResolution, lexer.ConfStrong, "wxh_res")
				bag.Media = append(bag.Media, MediaCandidate{
					Kind:     ruleset.KindResolution,
					Value:    res,
					TokIdx:   ti,
					BlockIdx: bi,
					Conf:     lexer.ConfStrong,
					Reason:   "wxh_res",
				})
				continue
			}

			// 词元级发布日期
			if y, ok := lexer.IsReleaseDateFormat(txt); ok {
				doc.SetToken(ti, ruleset.KindDate, lexer.ConfStrong, "token_date")
				bag.Media = append(bag.Media, MediaCandidate{
					Kind:     ruleset.KindDate,
					Value:    txt,
					Year:     y,
					TokIdx:   ti,
					BlockIdx: bi,
					Conf:     lexer.ConfStrong,
					Reason:   "token_date",
				})
				continue
			}

			// 括号内点号连接的平台+来源词（如 ABEMA.WEB-DL / MW.WEB-DL / YTB.WEB-DL）
			if b.Enclosed() && strings.IndexByte(txt, '.') > 0 {
				if tryParseDotCompound(doc, ti, bi, txt, rules, bag) {
					continue
				}
			}

			// 通用多段连字符复合词（支持 HEVC-10bit-AAC、WEB-DL-1080p 以及末尾 Scene 组 H.264-VARYG）
			if strings.IndexByte(txt, '-') > 0 {
				isLastTok := !b.Enclosed() && bi == lastBI && ti == b.TokEnd-1
				if tryParseHyphenCompound(doc, ti, bi, txt, isLastTok, rules, bag) {
					continue
				}
			}

			// 通用中文/混合连写复合标签（如 简繁内封字幕、简日双语MP4、TVB粤语）
			tryParseCompound(doc, ti, bi, b.Enclosed(), rules, bag)
		}
	}
}

// tryParseDotCompound 处理括号内点号连接的平台+来源词（如 ABEMA.WEB-DL / MW.WEB-DL / YTB.WEB-DL）
func tryParseDotCompound(doc *lexer.Document, ti, bi int, s string, rules *ruleset.Compiled, bag *CandidateBag) bool {
	dot := strings.IndexByte(s, '.')
	if dot <= 0 || dot >= len(s)-1 {
		return false
	}
	left, right := s[:dot], s[dot+1:]
	eR, okR := rules.LookupDict(right)
	if !okR || eR.Kind != ruleset.KindSource {
		return false
	}
	doc.SetToken(ti, ruleset.KindSource, lexer.ConfStrong, "dot_source")
	if eL, okL := rules.LookupDict(left); okL {
		bag.AddDictValues(ti, bi, eL, lexer.ConfStrong, "dot_source")
	}
	bag.AddDictValues(ti, bi, eR, lexer.ConfStrong, "dot_source")
	return true
}

// tryParseHyphenCompound 使用最长词典前缀匹配拆分任意段数的连字符技术词
func tryParseHyphenCompound(doc *lexer.Document, ti, bi int, s string, allowSceneTail bool, rules *ruleset.Compiled, bag *CandidateBag) bool {
	var entries [6]ruleset.DictEntry
	entryCount := 0
	var sceneGroup string

	pos := 0
	for pos < len(s) {
		rem := s[pos:]
		matched := false
		// 从长到短尝试在 '-' 边界或结尾处匹配词典
		for end := len(rem); end > 0; end-- {
			if end < len(rem) && rem[end] != '-' {
				continue
			}
			part := rem[:end]
			if e, ok := rules.LookupDict(part); ok {
				if entryCount < len(entries) {
					entries[entryCount] = e
					entryCount++
				}
				if end == len(rem) {
					pos = len(s)
				} else {
					pos += end + 1
				}
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		// 若已匹配至少一个前导技术词，且剩余部分为末尾 Scene 组名（如 H.264-VARYG）
		if allowSceneTail && entryCount > 0 && strings.IndexByte(rem, '-') < 0 && isSceneGroupSuffix(rem) {
			sceneGroup = rem
			pos = len(s)
			break
		}
		return false
	}

	if entryCount == 0 {
		return false
	}

	doc.SetToken(ti, entries[0].Kind, lexer.ConfStrong, "hyphen_compound")
	for i := 0; i < entryCount; i++ {
		bag.AddDictValues(ti, bi, entries[i], lexer.ConfStrong, "hyphen_compound")
	}
	if sceneGroup != "" {
		bag.Groups = append(bag.Groups, GroupCandidate{
			Values:   []string{sceneGroup},
			BlockIdx: bi,
			TokIdx:   ti,
			Conf:     lexer.ConfStrong,
			Reason:   "scene_suffix",
		})
	}
	return true
}

// tryParseCompound 扫描中文/混合连写复合标签（要求 100% 消费整词，零误伤番名）
func tryParseCompound(doc *lexer.Document, ti, bi int, enclosed bool, rules *ruleset.Compiled, bag *CandidateBag) bool {
	s := doc.Tokens[ti].Text
	hasNonASCII := false
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			hasNonASCII = true
			break
		}
	}
	if !hasNonASCII || (!enclosed && utf8.RuneCountInString(s) == 1) {
		return false
	}

	pieces := rules.CompoundPieces()
	var matchedPieces [8]ruleset.CompoundPiece
	matchCount := 0
	semanticCount := 0
	primaryKind := ruleset.KindUnknown

	for pos := 0; pos < len(s); {
		matched := false
		rem := s[pos:]
		for _, piece := range pieces {
			// 非括号内不允许 Source/Tag 参与连写拼接，避免误伤裸文本标题
			if !enclosed && (piece.Kind == ruleset.KindSource || piece.Kind == ruleset.KindTag) {
				continue
			}
			if len(rem) < len(piece.Text) {
				continue
			}
			ok := strings.HasPrefix(rem, piece.Text)
			if piece.ASCIIFold {
				ok = lexer.HasPrefixFoldASCII(rem, piece.Text)
			}
			if !ok {
				continue
			}
			if matchCount < len(matchedPieces) {
				matchedPieces[matchCount] = piece
				matchCount++
			}
			if piece.Kind != ruleset.KindNoise {
				semanticCount++
				if primaryKind == ruleset.KindUnknown || piece.Kind == ruleset.KindSubLang {
					primaryKind = piece.Kind
				}
			}
			pos += len(piece.Text)
			matched = true
			break
		}
		if !matched {
			return false
		}
	}

	if semanticCount == 0 || primaryKind == ruleset.KindUnknown {
		return false
	}

	doc.SetToken(ti, primaryKind, lexer.ConfStrong, "compound_tag")
	for i := 0; i < matchCount; i++ {
		p := matchedPieces[i]
		if p.Kind == ruleset.KindNoise || p.Norm == "" {
			continue
		}
		bag.Media = append(bag.Media, MediaCandidate{
			Kind:     p.Kind,
			Value:    p.Norm,
			TokIdx:   ti,
			BlockIdx: bi,
			Conf:     lexer.ConfStrong,
			Reason:   "compound_tag",
		})
	}
	return true
}

// ParseYear 解析 4 位合法年份（1950..2099）
func ParseYear(s string) (int, bool) {
	if len(s) != 4 {
		return 0, false
	}
	y, ok := lexer.ParseUint(s)
	return y, ok && y >= 1950 && y <= 2099
}

// BareResolutionHeight 匹配无 'p' 后缀的独立分辨率高度（480/720/1080/2160）
func BareResolutionHeight(s string) (string, bool) {
	switch s {
	case "480":
		return "480p", true
	case "720":
		return "720p", true
	case "1080":
		return "1080p", true
	case "2160":
		return "2160p", true
	default:
		return "", false
	}
}

// ParseWxHResolution 解析 WxH 格式分辨率（如 1920x1080 / 1280×720）
func ParseWxHResolution(s string) (string, bool) {
	sepIdx, sepLen := -1, 1
	for i := 0; i < len(s); i++ {
		if s[i] == 'x' || s[i] == 'X' {
			sepIdx = i
			break
		}
		if s[i] >= utf8.RuneSelf {
			r, sz := utf8.DecodeRuneInString(s[i:])
			if r == '×' {
				sepIdx, sepLen = i, sz
				break
			}
			return "", false
		}
	}
	if sepIdx < 3 || sepIdx > 4 {
		return "", false
	}
	wStr, hStr := s[:sepIdx], s[sepIdx+sepLen:]
	if len(hStr) < 3 || len(hStr) > 4 {
		return "", false
	}
	w, okW := lexer.ParseUint(wStr)
	h, okH := lexer.ParseUint(hStr)
	if !okW || !okH || w < 320 || h < 240 {
		return "", false
	}
	switch {
	case h == 2160 || w == 3840:
		return "2160p", true
	case h == 1080 || w == 1920:
		return "1080p", true
	case h == 720 || w == 1280:
		return "720p", true
	case h == 480:
		return "480p", true
	default:
		return wStr + "x" + hStr, true
	}
}

func isAudioChannel(s string) bool {
	return s == "2.0" || s == "5.1" || s == "7.1" || s == "1.0"
}

func isFrameRate(s string) bool {
	return len(s) > 3 && lexer.HasSuffixFoldASCII(s, "fps") && IsNumberOrDecimal(s[:len(s)-3])
}

func isSceneGroupSuffix(s string) bool {
	if len(s) < 2 || len(s) > 20 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !lexer.IsASCIILetter(s[i]) && !lexer.IsASCIIDigit(s[i]) {
			return false
		}
	}
	return true
}
