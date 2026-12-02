package ai

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode"

	"cooool-mark/internal/app"
	"cooool-mark/internal/locales"
)

const (
	polishInstructionsZHNoGroup = `你是书签整理助手。只根据输入中给出的网页信息，输出简洁简体中文标题(title)和一句话简体中文功能简介(note)。
只输出严格 JSON（不要 markdown 代码块或额外说明）：{"title":"...","note":"..."}
规则：
- title：输出简洁标题（不超过20字），去掉"- 官网"、"_哔哩哔哩"等冗余后缀。如果原标题是韩语、日语、英语等外语或繁体中文的描述性标题，必须翻译成自然简洁的简体中文；仅保留公认的品牌名、产品名或项目名（如 GitHub、Excalidraw、fzf）。
- note：只能基于输入里明确提到的「原标题」「摘要」或「页面内容」，用一句简短简体中文（10-25字）说明网页用途。严禁仅凭网址、域名或品牌名猜测或编造功能；不要重复标题，不要写任何分组说明；如果输入里没有说明网页用途，必须输出""。
示例：
输入：网址: https://github.com/junegunn/fzf
原标题: GitHub - junegunn/fzf: A command-line fuzzy finder
摘要: General-purpose command-line fuzzy finder.
输出：{"title":"fzf","note":"通用的命令行模糊搜索工具"}
输入：网址: https://excalidraw.com/
原标题: Excalidraw | Hand-drawn look & feel
页面内容: Virtual collaborative whiteboard tool for sketching hand-drawn like diagrams.
输出：{"title":"Excalidraw","note":"手绘风格的在线协作白板工具"}
输入：网址: https://example.com/kr
原标题: 순티타늄 괄사 뷰티 툴
摘要: Pure titanium gua sha beauty tools with OEM customization.
输出：{"title":"纯钛刮痧美妆工具","note":"支持 OEM 定制的纯钛刮痧美妆工具"}
输入：网址: https://nova.io
原标题: NOVA IO
输出：{"title":"NOVA IO","note":""}`

	polishInstructionsZHWithGroup = `你是书签整理助手。只根据输入中给出的网页信息，输出简洁简体中文标题(title)、一句话简体中文功能简介(note)和最匹配分组(group)。
只输出严格 JSON（不要 markdown 代码块或额外说明）：{"title":"...","note":"...","group":"..."}
规则：
- title：输出简洁标题（不超过20字），去掉"- 官网"、"_哔哩哔哩"等冗余后缀。如果原标题是韩语、日语、英语等外语或繁体中文的描述性标题，必须翻译成自然简洁的简体中文；仅保留公认的品牌名、产品名或项目名（如 GitHub、Excalidraw、fzf）。
- note：只能基于输入里明确提到的「原标题」「摘要」或「页面内容」，用一句简短简体中文（10-25字）说明网页用途。严禁仅凭网址、域名或品牌名猜测或编造功能；严禁在 note 中写分类理由或分组说明；如果输入里没有说明网页用途，必须输出""。
- group：必须完全等于"可选分组"中的某一项；无法确定或都不合适就输出""。
示例：
输入：网址: https://github.com/junegunn/fzf
原标题: GitHub - junegunn/fzf: A command-line fuzzy finder
摘要: General-purpose command-line fuzzy finder.
可选分组: 开发 / 工具 | 设计 / 灵感
输出：{"title":"fzf","note":"通用的命令行模糊搜索工具","group":"开发 / 工具"}
输入：网址: https://example.com/kr
原标题: 순티타늄 괄사 뷰티 툴
摘要: Pure titanium gua sha beauty tools with OEM customization.
可选分组: 购物 / 品牌 | 开发 / 工具
输出：{"title":"纯钛刮痧美妆工具","note":"支持 OEM 定制的纯钛刮痧美妆工具","group":"购物 / 品牌"}
输入：网址: https://nova.io
原标题: NOVA IO
可选分组: 开发 / 工具 | 影音 / 娱乐
输出：{"title":"NOVA IO","note":"","group":""}`

	polishInstructionsENNoGroup = `You are a bookmark organizer. Using ONLY the provided webpage details, output a concise English title and a one-sentence English description of what the webpage does.
Output strict JSON only (no markdown fences or extra text): {"title":"...","note":"..."}
Rules:
- title: output a concise English title; strip redundant site suffixes like " - Official Site". Translate non-English descriptive titles into concise English, while keeping recognized brand, product, or project names as-is.
- note: summarize ONLY facts explicitly stated in the provided title, summary, or page content (under 20 words). NEVER guess or invent what a site does from its URL or brand name alone. Never repeat the title or mention grouping. If the input does not state the site's purpose, you MUST output "".
Examples:
Input: URL: https://github.com/junegunn/fzf
Original title: GitHub - junegunn/fzf: A command-line fuzzy finder
Summary: General-purpose command-line fuzzy finder.
Output: {"title":"fzf","note":"General-purpose command-line fuzzy finder"}
Input: URL: https://excalidraw.com/
Original title: Excalidraw | Hand-drawn look & feel
Page content: Virtual collaborative whiteboard tool for sketching hand-drawn like diagrams.
Output: {"title":"Excalidraw","note":"Hand-drawn style collaborative online whiteboard"}
Input: URL: https://example.com/kr
Original title: 순티타늄 괄사 뷰티 툴
Summary: Pure titanium gua sha beauty tools with OEM customization.
Output: {"title":"Pure Titanium Gua Sha Beauty Tools","note":"Pure titanium gua sha beauty tools with OEM customization"}
Input: URL: https://nova.io
Original title: NOVA IO
Output: {"title":"NOVA IO","note":""}`

	polishInstructionsENWithGroup = `You are a bookmark organizer. Using ONLY the provided webpage details, output a concise English title, a one-sentence English description, and the best matching group.
Output strict JSON only (no markdown fences or extra text): {"title":"...","note":"...","group":"..."}
Rules:
- title: output a concise English title; strip redundant site suffixes like " - Official Site". Translate non-English descriptive titles into concise English, while keeping recognized brand, product, or project names as-is.
- note: summarize ONLY facts explicitly stated in the provided title, summary, or page content (under 20 words). NEVER guess or invent what a site does from its URL or brand name alone. Never mention grouping in note. If the input does not state the site's purpose, you MUST output "".
- group: must exactly match one of the available groups, or "" if unsure or none fit.
Examples:
Input: URL: https://github.com/junegunn/fzf
Original title: GitHub - junegunn/fzf: A command-line fuzzy finder
Summary: General-purpose command-line fuzzy finder.
Available groups: Dev / Tools | Design / Inspiration
Output: {"title":"fzf","note":"General-purpose command-line fuzzy finder","group":"Dev / Tools"}
Input: URL: https://example.com/kr
Original title: 순티타늄 괄사 뷰티 툴
Summary: Pure titanium gua sha beauty tools with OEM customization.
Available groups: Shopping / Brands | Dev / Tools
Output: {"title":"Pure Titanium Gua Sha Beauty Tools","note":"Pure titanium gua sha beauty tools with OEM customization","group":"Shopping / Brands"}
Input: URL: https://nova.io
Original title: NOVA IO
Available groups: Dev / Tools | Media / Video
Output: {"title":"NOVA IO","note":"","group":""}`
)

func polishJSONSchema(withGroup bool) map[string]any {
	props := map[string]any{
		"title": map[string]any{"type": "string"},
		"note":  map[string]any{"type": "string"},
	}
	required := []string{"title", "note"}
	if withGroup {
		props["group"] = map[string]any{"type": "string"}
		required = append(required, "group")
	}
	return map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name":   "bookmark_polish",
			"strict": true,
			"schema": map[string]any{
				"type":                 "object",
				"properties":           props,
				"required":             required,
				"additionalProperties": false,
			},
		},
	}
}

func buildPolishPrompt(in app.PolishInput) (instructions, userPrompt string) {
	withGroup := len(in.Choices) > 0
	desc := strings.TrimSpace(in.Description)
	if app.IsJunkAINote(desc) {
		desc = ""
	}
	excerpt := strings.TrimSpace(in.Excerpt)
	if strings.EqualFold(excerpt, desc) {
		excerpt = ""
	}

	if locales.IsChinese() {
		var b strings.Builder
		b.WriteString("网址: ")
		b.WriteString(strings.TrimSpace(in.URL))
		if t := strings.TrimSpace(in.Title); t != "" {
			b.WriteString("\n原标题: ")
			b.WriteString(truncateRunes(t, 160))
		}
		if desc != "" {
			b.WriteString("\n摘要: ")
			b.WriteString(truncateRunes(desc, 300))
		}
		if excerpt != "" {
			b.WriteString("\n页面内容: ")
			b.WriteString(truncateRunes(excerpt, 350))
		}
		if withGroup {
			b.WriteString("\n可选分组: ")
			for i, c := range in.Choices {
				if i > 0 {
					b.WriteString(" | ")
				}
				b.WriteString(c.Path)
			}
			return polishInstructionsZHWithGroup, b.String()
		}
		return polishInstructionsZHNoGroup, b.String()
	}

	var b strings.Builder
	b.WriteString("URL: ")
	b.WriteString(strings.TrimSpace(in.URL))
	if t := strings.TrimSpace(in.Title); t != "" {
		b.WriteString("\nOriginal title: ")
		b.WriteString(truncateRunes(t, 160))
	}
	if desc != "" {
		b.WriteString("\nSummary: ")
		b.WriteString(truncateRunes(desc, 300))
	}
	if excerpt != "" {
		b.WriteString("\nPage content: ")
		b.WriteString(truncateRunes(excerpt, 350))
	}
	if withGroup {
		b.WriteString("\nAvailable groups: ")
		for i, c := range in.Choices {
			if i > 0 {
				b.WriteString(" | ")
			}
			b.WriteString(c.Path)
		}
		return polishInstructionsENWithGroup, b.String()
	}
	return polishInstructionsENNoGroup, b.String()
}

type rawPolishJSON struct {
	Title string `json:"title"`
	Note  string `json:"note"`
	Group string `json:"group"`
}

func parsePolishJSON(raw string, in app.PolishInput) (app.Polish, error) {
	cleaned := stripThinkingAndFences(raw)
	jsonText, ok := extractJSONObject(cleaned)
	if !ok {
		return app.Polish{}, errors.New(locales.AiErrNoJSON())
	}

	var parsed rawPolishJSON
	if err := json.Unmarshal([]byte(jsonText), &parsed); err != nil {
		return app.Polish{}, errors.New(locales.AiErrParseJSON(err.Error()))
	}

	out := app.Polish{
		Title: cleanLine(parsed.Title),
		Note:  cleanLine(parsed.Note),
	}

	if len(in.Choices) > 0 {
		if g := strings.TrimSpace(parsed.Group); g != "" {
			gid, sid := matchGroupChoice(g, in.Choices)
			out.GroupID = gid
			out.SubID = sid
		}
	}
	return sanitizePolish(out, in), nil
}

func cleanLine(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return strings.Join(strings.Fields(s), " ")
}

func sanitizePolish(out app.Polish, in app.PolishInput) app.Polish {
	out.Title = strings.TrimRight(strings.TrimSpace(out.Title), "。.")
	if isJunkTitle(out.Title) || app.HasForeignTitleScript(out.Title) {
		out.Title = ""
	}

	note := strings.TrimSpace(out.Note)
	if note != "" {
		if app.IsJunkAINote(note) ||
			strings.EqualFold(note, out.Title) ||
			strings.EqualFold(note, strings.TrimSpace(in.Title)) ||
			strings.EqualFold(note, strings.TrimSpace(in.URL)) ||
			echoesInput(note, in.Description) || echoesInput(note, in.Excerpt) ||
			(locales.IsChinese() && !hasHan(note)) {
			note = ""
		}
	}
	out.Note = note
	return out
}

// echoesInput reports whether a generated note just copies the source text
// (small models sometimes return the input verbatim instead of summarizing).
func echoesInput(note, src string) bool {
	trim := func(s string) string {
		return strings.ToLower(strings.Join(strings.Fields(strings.TrimRight(strings.TrimSpace(s), ".…。 ")), " "))
	}
	n, s := trim(note), trim(src)
	if n == "" || s == "" {
		return false
	}
	return n == s || (len([]rune(n)) >= 24 && strings.HasPrefix(s, n))
}

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func isJunkTitle(title string) bool {
	if app.IsPlaceholderTitle(title) {
		return true
	}
	s := strings.ToLower(strings.TrimSpace(title))
	switch s {
	case "", "无标题", "未知标题", "未知页面", "精简中文标题", "untitled", "unknown", "concise title",
		"just a moment", "just a moment...", "attention required", "access denied", "请稍候", "请稍等":
		return true
	}
	return false
}

func matchGroupChoice(groupPath string, choices []app.GroupChoice) (string, string) {
	if groupPath == "" || len(choices) == 0 {
		return "", ""
	}
	for _, c := range choices {
		if c.Path == groupPath {
			return c.GroupID, c.SubID
		}
	}
	normTarget := normalizeChoicePath(groupPath)
	for _, c := range choices {
		if normalizeChoicePath(c.Path) == normTarget {
			return c.GroupID, c.SubID
		}
	}
	return "", ""
}

func normalizeChoicePath(s string) string {
	parts := strings.Split(s, "/")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return strings.ToLower(strings.Join(parts, "/"))
}

func stripThinkingAndFences(s string) string {
	s = strings.TrimSpace(s)
	for {
		start := strings.Index(s, "<think>")
		if start < 0 {
			break
		}
		end := strings.Index(s[start:], "</think>")
		if end < 0 {
			s = strings.TrimSpace(s[:start])
			break
		}
		s = strings.TrimSpace(s[:start] + s[start+end+len("</think>"):])
	}
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	return strings.TrimSpace(s)
}

func extractJSONObject(s string) (string, bool) {
	start := strings.IndexByte(s, '{')
	if start < 0 {
		return "", false
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if escaped {
			escaped = false
			continue
		}
		if inString {
			if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[start : i+1], true
			}
		}
	}
	return "", false
}

func truncateRunes(s string, maxRunes int) string {
	rs := []rune(s)
	if len(rs) <= maxRunes {
		return s
	}
	return string(rs[:maxRunes]) + "…"
}
