package app

import (
	"slices"
	"strings"
	"time"

	"cooool-mark/internal/model"
)

// Search sources are managed in Settings → Search; ordinary bookmark lists
// leave them out unless Settings.ShowTemplatesInList is on.

// ListRev is lib.Revision combined with the settings that reshape bookmark
// lists and engine rows, the key of every view cache built from them.
func (a *App) ListRev(lib *model.Library) int64 {
	if lib == nil {
		return a.listGen << 40
	}
	return lib.Revision + a.listGen<<40
}

// Listed reports whether b shows among ordinary bookmarks.
func (a *App) Listed(b *model.Bookmark) bool {
	return b != nil && (a.Settings.ShowTemplatesInList || !b.IsTemplate())
}

// FilterListed drops what Listed hides, reusing bs.
func (a *App) FilterListed(bs []*model.Bookmark) []*model.Bookmark {
	if a.Settings.ShowTemplatesInList {
		return bs
	}
	return slices.DeleteFunc(bs, func(b *model.Bookmark) bool { return !a.Listed(b) })
}

// FilterListedHits drops hits whose bookmark Listed hides, reusing hs.
func (a *App) FilterListedHits(hs []Hit) []Hit {
	if a.Settings.ShowTemplatesInList {
		return hs
	}
	return slices.DeleteFunc(hs, func(h Hit) bool { return !a.Listed(h.B) })
}

// SetShowTemplatesInList switches templates in or out of ordinary lists.
func (a *App) SetShowTemplatesInList(on bool) {
	if a.Settings.ShowTemplatesInList == on {
		return
	}
	a.Settings.ShowTemplatesInList = on
	a.listGen++
	a.SaveSettings()
	a.Invalidate()
}

// SetSearchFallback sets what Enter searches with when nothing is picked.
func (a *App) SetSearchFallback(v string) {
	if a.Settings.SearchFallback == v {
		return
	}
	a.Settings.SearchFallback = v
	a.listGen++
	a.SaveSettings()
	a.Invalidate()
}

// FallbackEngine is the engine Enter searches with when nothing is picked
// and no bookmark matches, or nil when Enter waits for a pick.
func (a *App) FallbackEngine() *model.Bookmark {
	engines := a.Engines()
	switch fb := a.Settings.SearchFallback; fb {
	case "":
		if len(engines) > 0 {
			return engines[0]
		}
	case model.SearchFallbackNone:
	default:
		for _, b := range engines {
			if b.ID == fb {
				return b
			}
		}
	}
	return nil
}

// SearchRows returns Engines() with the fallback engine first, and whether
// Enter may search with that first row when nothing else is picked.
func (a *App) SearchRows() (engines []*model.Bookmark, auto bool) {
	engines = a.Engines()
	fb := a.FallbackEngine()
	if fb == nil {
		return engines, false
	}
	if i := slices.Index(engines, fb); i > 0 {
		out := make([]*model.Bookmark, 0, len(engines))
		out = append(out, fb)
		out = append(out, engines[:i]...)
		out = append(out, engines[i+1:]...)
		engines = out
	}
	return engines, true
}

// templateMarks are the placeholders a pasted template may use for the query.
var templateMarks = []string{"{关键词}", "{搜索词}", "{keyword}", "{q}", "%s"}

// NormalizeTemplateURL trims raw and rewrites any known placeholder into
// {query}, the one the library stores.
func NormalizeTemplateURL(raw string) string {
	s := strings.TrimSpace(raw)
	for _, m := range templateMarks {
		s = strings.ReplaceAll(s, m, "{query}")
	}
	return s
}

// HasTemplateMark reports whether raw holds a query placeholder.
func HasTemplateMark(raw string) bool {
	return strings.Contains(NormalizeTemplateURL(raw), "{query}")
}

// FillTemplate is the URL a template opens for query, as Open builds it.
func FillTemplate(rawURL, query string) string {
	if strings.TrimSpace(query) == "" {
		return TemplateHome(rawURL)
	}
	return model.EnsureURLScheme(strings.ReplaceAll(rawURL, "{query}", urlQueryEscape(query)))
}

// AddEngine saves a new search template at the end of the engine list and
// fetches its site icon in the background. It returns the new ID.
func (a *App) AddEngine(title, rawURL string, kws []string) string {
	if a == nil || a.Store == nil {
		return ""
	}
	rawURL = NormalizeTemplateURL(rawURL)
	title = strings.TrimSpace(title)
	if title == "" {
		title = domainStem(rawURL)
	}
	a.EnsurePlace()
	id := a.saveBookmark(model.Bookmark{
		Title:    title,
		URL:      rawURL,
		GroupID:  a.Group,
		SubID:    a.Sub,
		Keywords: NormalizeKeywords(kws),
	}, false, false)
	if id == "" {
		return ""
	}
	a.Store.Update(func(l *model.Library) {
		now := time.Now()
		var rest []*model.Bookmark
		var added *model.Bookmark
		for _, b := range orderedTemplates(l, true) {
			if b.ID == id {
				added = b
			} else {
				rest = append(rest, b)
			}
		}
		if added != nil {
			rest = append(rest, added)
		}
		for i, b := range rest {
			if want := float64(i + 1); b.SearchRank != want {
				b.SearchRank = want
				b.UpdatedAt = now
			}
		}
	})
	a.EnrichBookmark(id, EnrichOptions{Fetch: true})
	return id
}

// UpdateEngine saves a search template's name, URL and trigger words. A
// changed site fetches a new icon.
func (a *App) UpdateEngine(id, title, rawURL string, kws []string) {
	if a == nil || a.Store == nil {
		return
	}
	cur := a.Store.Lib().Bookmark(id)
	if cur == nil || cur.InTrash() {
		return
	}
	b := *cur
	rawURL = NormalizeTemplateURL(rawURL)
	title = strings.TrimSpace(title)
	if title == "" {
		title = domainStem(rawURL)
	}
	siteChanged := TemplateHome(model.EnsureURLScheme(rawURL)) != TemplateHome(b.URL)
	b.Title = title
	b.URL = rawURL
	b.Keywords = NormalizeKeywords(kws)
	if siteChanged && b.Icon.Image != "" {
		b.Icon = defaultIcon(title, model.EnsureURLScheme(rawURL))
	}
	a.saveBookmark(b, false, false)
	if siteChanged {
		a.EnrichBookmark(id, EnrichOptions{Fetch: true})
	}
}
