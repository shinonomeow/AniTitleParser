package anititleparser

import "strings"

// classify 执行 Pass 1 ~ Pass 4 主流程编排
func (p *Parser) classify(s string, meta *Metadata) {
	p.pass1Static(meta)
	p.pass2StrongNumbers(meta)
	p.pass2bPostAnchorDict(meta)
	p.pass3WeakDisambiguate(s, meta)
	p.pass4GroupFallback(meta)
}

func (p *Parser) markBlock(b *Block, role BlockRole, kind TokenKind) {
	b.Role = role
	for ti := b.TokStart; ti < b.TokEnd; ti++ {
		p.tokens[ti].Kind = kind
	}
}

// Pass 1：块级噪声/大小/CRC/日期/字幕组 + 词元级词典查表
func (p *Parser) pass1Static(meta *Metadata) {
	for bi := range p.blocks {
		b := &p.blocks[bi]
		if b.Role == roleAlias {
			continue
		}

		if b.Enclosed {
			if p.rules.isNoiseBlock(b.Raw) || isFileSizeBlock(p.tokens[b.TokStart:b.TokEnd]) ||
				(b.TokEnd-b.TokStart == 1 && isCRC32(p.tokens[b.TokStart].Text)) {
				p.markBlock(b, roleNoise, kindNoise)
				continue
			}

			// 多词整块标签（如 [Multiple Subtitle]）
			if b.TokEnd-b.TokStart > 1 {
				if e, ok := p.rules.lookupDict(b.Raw); ok && e.kind == kindTag {
					applyDictEntryValues(e, meta)
					p.markBlock(b, roleTech, kindTag)
					continue
				}
			}

			if b.TokEnd-b.TokStart == 1 && !p.tokens[b.TokStart].Protected {
				t0 := &p.tokens[b.TokStart]
				if y, ok := parseReleaseDate(t0.Text); ok {
					t0.Kind, b.Role = kindDate, roleTech
					if meta.ReleaseDate == "" {
						meta.ReleaseDate = t0.Text
					}
					if meta.Year == 0 {
						meta.Year = y
					}
					continue
				}
				if y, ok := parseYear(t0.Text); ok {
					t0.Kind, b.Role = kindYear, roleTech
					if meta.Year == 0 {
						meta.Year = y
					}
					continue
				}
			}

			if bi <= 2 && p.tryMatchGroupBlock(b, meta) {
				continue
			}
		}

		p.classifyBlockTokensStatic(b, bi == len(p.blocks)-1, meta)
	}
}

func (p *Parser) tryMatchGroupBlock(b *Block, meta *Metadata) bool {
	if b.OpenRune != '[' {
		return false
	}
	if canon, ok := p.rules.lookupGroup(b.Raw); ok {
		meta.Groups = appendUnique(meta.Groups, canon)
		p.markBlock(b, roleGroup, kindGroup)
		return true
	}
	if strings.IndexByte(b.Raw, '&') >= 0 {
		parts := strings.Split(b.Raw, "&")
		matchedKnown := 0
		for _, part := range parts {
			tr := strings.TrimSpace(part)
			if tr == "" {
				return false
			}
			if _, ok := p.rules.lookupGroup(tr); ok {
				matchedKnown++
			} else if !p.rules.hasGroupSuffix(tr) {
				if _, isDict := p.rules.lookupDict(tr); isDict {
					return false
				}
			}
		}
		if matchedKnown > 0 {
			for _, part := range parts {
				tr := strings.TrimSpace(part)
				if canon, ok := p.rules.lookupGroup(tr); ok {
					meta.Groups = appendUnique(meta.Groups, canon)
				} else {
					meta.Groups = appendUnique(meta.Groups, tr)
				}
			}
			p.markBlock(b, roleGroup, kindGroup)
			return true
		}
	}
	if p.rules.hasGroupSuffix(b.Raw) && !p.rules.isNoiseBlock(b.Raw) {
		meta.Groups = appendUnique(meta.Groups, b.Raw)
		p.markBlock(b, roleGroup, kindGroup)
		return true
	}
	return false
}

func (p *Parser) classifyBlockTokensStatic(b *Block, isLastBlock bool, meta *Metadata) {
	for ti := b.TokStart; ti < b.TokEnd; ti++ {
		tok := &p.tokens[ti]
		if tok.Kind != kindUnknown || tok.Protected {
			continue
		}
		if p.rules.isNoiseToken(tok.Text) {
			tok.Kind = kindNoise
			continue
		}
		if ti > b.TokStart && p.tokens[ti-1].Kind == kindAudio && isAudioChannel(tok.Text) {
			tok.Kind = kindAudio
			continue
		}
		if entry, ok := p.rules.lookupDict(tok.Text); ok && (!entry.strictContext || b.Enclosed) {
			applyDictEntry(tok, entry, meta)
			continue
		}
		if isFrameRate(tok.Text) {
			tok.Kind = kindVideo
			continue
		}
		if res, ok := parseWxHResolution(tok.Text); ok {
			tok.Kind = kindResolution
			if meta.Resolution == "" {
				meta.Resolution = res
			}
			continue
		}
		if y, ok := parseReleaseDate(tok.Text); ok {
			tok.Kind = kindDate
			if meta.ReleaseDate == "" {
				meta.ReleaseDate = tok.Text
			}
			if meta.Year == 0 {
				meta.Year = y
			}
			continue
		}
		// 连字符复合技术词（MP4-AAC）或末尾英文 BT 组后缀（H.264-VARYG）
		if dash := strings.IndexByte(tok.Text, '-'); dash > 0 && dash < len(tok.Text)-1 {
			left, right := tok.Text[:dash], tok.Text[dash+1:]
			eL, okL := p.rules.lookupDict(left)
			eR, okR := p.rules.lookupDict(right)
			if okL && okR {
				applyDictEntry(tok, eL, meta)
				applyDictEntryValues(eR, meta)
				continue
			}
			if !b.Enclosed && isLastBlock && ti == b.TokEnd-1 && okL && isSceneGroupSuffix(right) {
				applyDictEntry(tok, eL, meta)
				if len(meta.Groups) == 0 {
					meta.Groups = appendUnique(meta.Groups, right)
				}
				continue
			}
		}
		tryParseSubCompound(tok, b.Enclosed, p.rules.subPieces, meta)
	}
}

// Pass 2：强特征数字状态机
func (p *Parser) pass2StrongNumbers(meta *Metadata) {
	for bi := range p.blocks {
		b := &p.blocks[bi]
		if b.Role == roleNoise || b.Role == roleGroup || b.Role == roleAlias {
			continue
		}
		for ti := b.TokStart; ti < b.TokEnd; ti++ {
			tok := &p.tokens[ti]
			if tok.Kind != kindUnknown || tok.Protected {
				continue
			}
			if sNum, eNum, eRaw, p5, ver, ok := parseSeasonEpisodeCombined(tok.Text); ok {
				tok.Kind = kindEpisode
				if meta.Season == 0 {
					meta.Season, meta.SeasonRaw = sNum, tok.Text
				}
				if !meta.Collection && meta.Episode == 0 && !meta.Point5 {
					meta.Episode, meta.EpisodeRaw, meta.Point5 = eNum, eRaw, p5
					if ver > 1 && meta.Version == 0 {
						meta.Version = ver
					}
				}
				continue
			}
			if isCol, st, ed, tag, ok := parseCollectionToken(tok.Text); ok && isCol {
				tok.Kind = kindCollection
				if !meta.Collection {
					meta.Collection, meta.EpisodeStart, meta.EpisodeEnd, meta.Episode = true, st, ed, 0
				}
				meta.Tags = appendUnique(meta.Tags, tag)
				continue
			}
			if sNum, sRaw, consumed, ok := p.tryParseStrongSeason(b, ti); ok {
				for k := 0; k < consumed; k++ {
					p.tokens[ti+k].Kind = kindSeason
				}
				if meta.Season == 0 {
					meta.Season, meta.SeasonRaw = sNum, sRaw
				}
				ti += consumed - 1
				continue
			}
			if eNum, eRaw, p5, ver, tag, ok := parseStrongEpisode(tok.Text, b.Enclosed, tok.DelimPrev); ok {
				tok.Kind = kindEpisode
				if !meta.Collection && meta.Episode == 0 && !meta.Point5 {
					meta.Episode, meta.EpisodeRaw, meta.Point5 = eNum, eRaw, p5
				}
				if ver > 1 && meta.Version == 0 {
					meta.Version = ver
				}
				meta.Tags = appendUnique(meta.Tags, tag)
				continue
			}
			if ver, ok := parseStandaloneVersion(tok.Text); ok && (b.Enclosed || tok.DelimPrev != 0) {
				tok.Kind = kindVersion
				if meta.Version == 0 {
					meta.Version = ver
				}
			}
		}
	}
}

// Pass 2b：在强锚点之后放宽 strictContext 词典匹配（如 "第05话 GB 720P MP4"）
func (p *Parser) pass2bPostAnchorDict(meta *Metadata) {
	seenAnchor := false
	for bi := range p.blocks {
		b := &p.blocks[bi]
		if b.Role == roleAlias || b.Role == roleNoise || b.Role == roleGroup {
			continue
		}
		for ti := b.TokStart; ti < b.TokEnd; ti++ {
			tok := &p.tokens[ti]
			if tok.Kind.isRightAnchor() {
				seenAnchor = true
				continue
			}
			if seenAnchor && tok.Kind == kindUnknown && !tok.Protected {
				if entry, ok := p.rules.lookupDict(tok.Text); ok {
					applyDictEntry(tok, entry, meta)
				}
			}
		}
	}
}

// Pass 3：上下文弱特征消歧
func (p *Parser) pass3WeakDisambiguate(full string, meta *Metadata) {
	// 紧跟集数后的绝对集数括号（如 17.5(65.5)）
	for bi := 1; bi < len(p.blocks); bi++ {
		b := &p.blocks[bi]
		if b.Enclosed && b.OpenRune == '(' && b.TokEnd-b.TokStart == 1 {
			t0 := &p.tokens[b.TokStart]
			prev := &p.blocks[bi-1]
			if t0.Kind == kindUnknown && isNumberOrDecimal(t0.Text) &&
				prev.TokEnd > prev.TokStart && p.tokens[prev.TokEnd-1].Kind == kindEpisode {
				p.markBlock(b, roleNoise, kindNoise)
			}
		}
	}

	if !meta.Collection && meta.Episode == 0 && !meta.Point5 {
		p.findWeakEpisode(meta)
	}

	// 无 'p' 后缀的独立分辨率括号（如 [12][1080]）
	for bi := range p.blocks {
		b := &p.blocks[bi]
		if b.Enclosed && b.TokEnd-b.TokStart == 1 && p.tokens[b.TokStart].Kind == kindUnknown {
			if res, ok := bareResolutionHeight(p.tokens[b.TokStart].Text); ok {
				p.tokens[b.TokStart].Kind, b.Role = kindResolution, roleTech
				if meta.Resolution == "" {
					meta.Resolution = res
				}
			}
		}
	}

	// 弱季度：紧贴集数之前的孤立数字 2..5（如 "碧蓝之海 2 - 04"）
	if meta.Season == 0 && (meta.Episode > 0 || meta.Point5 || meta.Collection) {
		for bi := range p.blocks {
			b := &p.blocks[bi]
			if b.Role == roleNoise || b.Role == roleGroup || b.Role == roleAlias {
				continue
			}
			for ti := b.TokStart + 1; ti < b.TokEnd; ti++ {
				if p.tokens[ti].Kind == kindEpisode || p.tokens[ti].Kind == kindCollection {
					prev := &p.tokens[ti-1]
					if prev.Kind == kindUnknown && !prev.Protected && prev.DelimPrev == ' ' && len(prev.Text) == 1 {
						if n, ok := parseUint(prev.Text); ok && n >= 2 && n <= 5 {
							prev.Kind = kindSeason
							meta.Season, meta.SeasonRaw = n, prev.Text
							goto doneWeakSeason
						}
					}
				}
			}
		}
	}
doneWeakSeason:

	// 单集副标题（如 [第1071集 工藤优作的推理秀（前篇）]）
	for bi := range p.blocks {
		b := &p.blocks[bi]
		if !b.Enclosed || b.Role == roleAlias || b.Role == roleGroup || b.Role == roleNoise {
			continue
		}
		if b.TokEnd-b.TokStart > 1 && p.tokens[b.TokStart].Kind == kindEpisode {
			firstUnk, lastUnk := -1, -1
			for ti := b.TokStart + 1; ti < b.TokEnd; ti++ {
				if p.tokens[ti].Kind == kindUnknown {
					if firstUnk < 0 {
						firstUnk = ti
					}
					lastUnk = ti
				}
			}
			if firstUnk >= 0 {
				b.Role = roleEpisode
				if meta.EpisodeTitle == "" {
					meta.EpisodeTitle = trimTitlePunct(full[p.tokens[firstUnk].Start:p.tokens[lastUnk].End])
				}
			}
		}
	}
}

func (p *Parser) findWeakEpisode(meta *Metadata) {
	// 优先级 1：裸文本中独立 '-' 引导的数字（如 " - 01"）
	for bi := range p.blocks {
		b := &p.blocks[bi]
		if b.Enclosed || b.Role != roleUnknown {
			continue
		}
		for ti := b.TokStart; ti < b.TokEnd; ti++ {
			tok := &p.tokens[ti]
			if tok.Kind != kindUnknown || tok.Protected || tok.DelimPrev != '-' {
				continue
			}
			if ti+1 < b.TokEnd && p.tokens[ti+1].Kind == kindUnknown && p.tokens[ti+1].DelimPrev == '_' {
				continue
			}
			if ti == b.TokEnd-1 || p.tokens[ti+1].Kind.isRightAnchor() {
				if n, ok := parseEpisodeNumber(tok.Text); ok {
					tok.Kind = kindEpisode
					meta.Episode, meta.EpisodeRaw = n, tok.Text
					return
				}
			}
		}
	}

	// 优先级 2：独立方括号纯数字（如 [22]）
	for bi := range p.blocks {
		b := &p.blocks[bi]
		if !b.Enclosed || b.OpenRune != '[' || b.Role != roleUnknown || b.TokEnd-b.TokStart != 1 {
			continue
		}
		tok := &p.tokens[b.TokStart]
		if tok.Kind != kindUnknown || tok.Protected {
			continue
		}
		if _, isRes := bareResolutionHeight(tok.Text); isRes {
			continue
		}
		if n, ok := parseEpisodeNumber(tok.Text); ok {
			tok.Kind, b.Role = kindEpisode, roleEpisode
			meta.Episode, meta.EpisodeRaw = n, tok.Text
			return
		}
	}

	// 优先级 3：裸文本块末尾（或右锚点前）的孤立数字（如 "第二季 07" / "僵尸搜索中 08|..."）
	for bi := range p.blocks {
		b := &p.blocks[bi]
		if b.Enclosed || b.Role != roleUnknown {
			continue
		}
		for ti := b.TokEnd - 1; ti >= b.TokStart; ti-- {
			tok := &p.tokens[ti]
			if tok.Kind.isRightAnchor() {
				continue
			}
			if tok.Kind != kindUnknown || tok.Protected || ti == b.TokStart {
				break
			}
			if _, isRes := bareResolutionHeight(tok.Text); isRes {
				break
			}
			if n, ok := parseEpisodeNumber(tok.Text); ok {
				tok.Kind = kindEpisode
				meta.Episode, meta.EpisodeRaw = n, tok.Text
				for tj := b.TokStart + 1; tj < ti; tj++ {
					if p.tokens[tj].Kind == kindUnknown && p.tokens[tj].Text == tok.Text &&
						tj+1 < b.TokEnd && p.tokens[tj+1].DelimPrev == '|' {
						p.tokens[tj].Kind = kindEpisode
					}
				}
				return
			}
			break
		}
	}
}

// Pass 4：字幕组位置兜底（仅当候选组块之后仍有标题承载区时生效）
func (p *Parser) pass4GroupFallback(meta *Metadata) {
	if len(meta.Groups) > 0 || len(p.blocks) < 2 {
		return
	}
	candIdx := -1
	for bi := 0; bi < len(p.blocks) && bi <= 2; bi++ {
		b := &p.blocks[bi]
		if !b.Enclosed {
			break
		}
		if b.Role == roleNoise || b.Role == roleTech || b.Role == roleAlias {
			continue
		}
		if b.OpenRune != '[' || b.Role != roleUnknown {
			break
		}
		allKnown := b.TokEnd > b.TokStart
		for ti := b.TokStart; ti < b.TokEnd; ti++ {
			if p.tokens[ti].Kind == kindUnknown {
				allKnown = false
				break
			}
		}
		if allKnown {
			continue
		}
		candIdx = bi
		break
	}
	if candIdx < 0 {
		return
	}

	b0 := &p.blocks[candIdx]
	for ti := b0.TokStart; ti < b0.TokEnd; ti++ {
		if p.tokens[ti].Kind != kindUnknown || p.tokens[ti].Protected {
			return
		}
	}
	hasLaterTitle := false
	for bi := candIdx + 1; bi < len(p.blocks); bi++ {
		b := &p.blocks[bi]
		if b.Role == roleAlias || b.Role == roleNoise || b.Role == roleEpisode || b.Role == roleGroup {
			continue
		}
		if p.blockHasUnknown(b) {
			hasLaterTitle = true
			break
		}
	}
	if !hasLaterTitle {
		return
	}
	for _, part := range strings.Split(b0.Raw, "&") {
		if g := strings.TrimSpace(part); g != "" {
			meta.Groups = appendUnique(meta.Groups, g)
		}
	}
	p.markBlock(b0, roleGroup, kindGroup)
}

func applyDictEntry(tok *Token, e dictEntry, meta *Metadata) {
	tok.Kind = e.kind
	applyDictEntryValues(e, meta)
}

func applyDictEntryValues(e dictEntry, meta *Metadata) {
	switch e.kind {
	case kindResolution:
		if meta.Resolution == "" {
			meta.Resolution = e.norm
		}
	case kindSource:
		if meta.Source == "" {
			meta.Source = e.norm
		}
	case kindVideo:
		meta.VideoCodecs = appendUnique(meta.VideoCodecs, e.norm)
		meta.VideoCodecs = appendUnique(meta.VideoCodecs, e.norm2)
	case kindAudio:
		meta.AudioCodecs = appendUnique(meta.AudioCodecs, e.norm)
	case kindContainer:
		if meta.Container == "" {
			meta.Container = e.norm
		}
	case kindSubLang:
		addSubLang(meta, e.norm)
		if e.norm2 != "" {
			addSubLang(meta, e.norm2)
		}
	case kindSubType:
		addSubType(meta, e.norm)
	case kindTag:
		meta.Tags = appendUnique(meta.Tags, e.norm)
	}
}

func addSubLang(meta *Metadata, lang string) {
	if lang == "" {
		return
	}
	for _, x := range meta.SubLangs {
		if x == lang {
			return
		}
	}
	meta.SubLangs = append(meta.SubLangs, lang)
	for i := len(meta.SubLangs) - 1; i > 0; i-- {
		if subLangOrder(meta.SubLangs[i]) < subLangOrder(meta.SubLangs[i-1]) {
			meta.SubLangs[i], meta.SubLangs[i-1] = meta.SubLangs[i-1], meta.SubLangs[i]
		}
	}
}

func subLangOrder(lang string) int {
	switch lang {
	case "简":
		return 1
	case "繁":
		return 2
	case "日":
		return 3
	case "英":
		return 4
	default:
		return 5
	}
}

func addSubType(meta *Metadata, typ string) {
	if typ == "" {
		return
	}
	if meta.SubType == "" || subTypePriority(typ) > subTypePriority(meta.SubType) {
		meta.SubType = typ
	}
}

func subTypePriority(typ string) int {
	switch typ {
	case "内封", "外挂", "内嵌", "硬字幕", "软字幕":
		return 3
	case "ASS", "SRT", "PGS":
		return 2
	default:
		return 1
	}
}
