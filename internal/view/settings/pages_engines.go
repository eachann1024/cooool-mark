package settings

import (
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/mozillazg/go-pinyin"

	"cooool-mark/internal/app"
	"cooool-mark/internal/locales"
	"cooool-mark/internal/model"
	"cooool-mark/internal/theme"
	"cooool-mark/internal/widget"
)

// newEngineID selects the unsaved draft of a new search source.
const newEngineID = "~new"

// engineState is the Search page: a filterable list of search sources on
// the left, the chosen one's editor on the right.
type engineState struct {
	sel   string // chosen ID, newEngineID for a new draft
	query string
	try   string

	// The editor's draft of sel, loaded from the library when loadedFor
	// differs from sel.
	loadedFor string
	title     string
	url       string
	kws       string
	err       string

	fallbackOpen bool
	// reveal scrolls the chosen row into view once.
	reveal bool
}

// draftURL shows a stored template with the locale's placeholder.
func draftURL(raw string) string {
	return strings.ReplaceAll(raw, "{query}", locales.SearchMark())
}

func (e *engineState) load(b *model.Bookmark) {
	e.err = ""
	if b == nil {
		e.loadedFor = e.sel
		e.title, e.url, e.kws = "", "", ""
		return
	}
	e.loadedFor = b.ID
	e.title = b.Title
	e.url = draftURL(b.URL)
	e.kws = strings.Join(b.Keywords, " ")
}

func (e *engineState) dirty(b *model.Bookmark) bool {
	if e.sel == newEngineID {
		return strings.TrimSpace(e.title) != "" || strings.TrimSpace(e.url) != "" || strings.TrimSpace(e.kws) != ""
	}
	if b == nil {
		return false
	}
	return strings.TrimSpace(e.title) != b.Title ||
		app.NormalizeTemplateURL(e.url) != b.URL ||
		strings.Join(app.NormalizeKeywords(strings.Fields(e.kws)), " ") != strings.Join(b.Keywords, " ")
}

// validate returns why the draft can't be saved, or "".
func (s *state) validateEngine(id string) string {
	e := &s.eng
	u := app.NormalizeTemplateURL(e.url)
	if u == "" {
		return locales.SearchErrURL()
	}
	if !strings.Contains(u, "{query}") {
		return locales.SearchErrMark()
	}
	if id == newEngineID {
		id = ""
	}
	for _, kw := range app.NormalizeKeywords(strings.Fields(e.kws)) {
		if owner := s.a.KeywordOwner(kw, id); owner != nil {
			return locales.SearchErrKeyword(kw, owner.Title)
		}
	}
	return ""
}

// saveEngine writes the draft; it reports whether it was saved.
func (s *state) saveEngine() bool {
	e := &s.eng
	if msg := s.validateEngine(e.sel); msg != "" {
		e.err = msg
		return false
	}
	kws := strings.Fields(e.kws)
	if e.sel == newEngineID {
		id := s.a.AddEngine(e.title, e.url, kws)
		if id == "" {
			return false
		}
		e.sel = id
		e.reveal = true
	} else {
		s.a.UpdateEngine(e.sel, e.title, e.url, kws)
	}
	e.loadedFor = ""
	e.err = ""
	return true
}

// pick moves the editor to id; an unsaved valid draft is saved first, an
// invalid one keeps the editor where it is.
func (s *state) pickEngine(id string, cur *model.Bookmark) {
	e := &s.eng
	if id == e.sel {
		return
	}
	if e.dirty(cur) && !s.saveEngine() {
		if e.err == "" {
			e.err = locales.SearchErrUnsaved()
		}
		return
	}
	e.sel = id
	e.loadedFor = ""
	e.err = ""
	e.reveal = true
}

func engineMatches(b *model.Bookmark, q string) bool {
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(b.Title), q) {
		return true
	}
	for _, k := range b.Keywords {
		if strings.Contains(k, q) {
			return true
		}
	}
	py := pinyin.LazyPinyin(b.Title, pinyin.Args{})
	if len(py) == 0 {
		return false
	}
	var initials strings.Builder
	for _, s := range py {
		if s != "" {
			initials.WriteByte(s[0])
		}
	}
	return strings.Contains(strings.Join(py, ""), q) || strings.Contains(initials.String(), q)
}

// pageEngines fills the content area below the header (no outer scroll).
func (s *state) pageEngines(c *ui.Context, p *theme.Palette) {
	a := s.a
	e := &s.eng
	all := a.AllTemplates()
	if a.FocusEngine != "" {
		e.sel, e.query, e.reveal = a.FocusEngine, "", true
		e.loadedFor = ""
		a.FocusEngine = ""
	}

	var cur *model.Bookmark
	if e.sel != newEngineID {
		i := slices.IndexFunc(all, func(b *model.Bookmark) bool { return b.ID == e.sel })
		if i < 0 {
			e.sel = ""
			if len(all) > 0 {
				e.sel = all[0].ID
				cur = all[0]
			}
		} else {
			cur = all[i]
		}
	}
	if e.loadedFor != e.sel {
		e.load(cur)
	}

	q := strings.ToLower(strings.TrimSpace(e.query))
	var shown []*model.Bookmark
	for _, b := range all {
		if engineMatches(b, q) {
			shown = append(shown, b)
		}
	}

	ui.Row(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		s.engineList(c, p, all, shown, cur)
		ui.Box(c).Width(1).FillHeight().Background(p.Line)
		widget.AutoScrollbar(c, ui.Scroll(c.Key("eng-detail-"+e.sel))).Grow(1).MinWidth(0).FillHeight().Padding(22, 28, 40, 28).Children(func() {
			ui.Column(c).MaxWidth(560).FillWidth().Gap(16).Children(func() {
				switch {
				case e.sel == newEngineID || cur != nil:
					s.engineDetail(c, p, all, cur)
				case len(all) == 0:
					s.engineEmpty(c, p, locales.SearchNoSources(), locales.SearchAddSource(), func() { s.pickEngine(newEngineID, cur) })
				}
			})
		})
	})
}

func (s *state) engineEmpty(c *ui.Context, p *theme.Palette, title, action string, onClick func()) {
	ui.Column(c).FillWidth().Padding(48, 16).Center().Gap(12).Children(func() {
		ui.Text(c, title).FontSize(13).TextColor(p.Muted).SingleLine()
		if btnSecondary(c, p, action).Clicked() {
			onClick()
		}
	})
}

// fallbackLabel names what Enter searches with.
func (s *state) fallbackLabel() string {
	switch fb := s.a.Settings.SearchFallback; fb {
	case "":
		return locales.SearchFallbackFirst()
	case model.SearchFallbackNone:
		return locales.SearchFallbackNone()
	default:
		if b := s.a.Store.Lib().Bookmark(fb); b != nil && !b.InTrash() {
			return b.Title
		}
		return locales.SearchFallbackNone()
	}
}

// fallbackPicker is the header's "Enter searches with" menu button.
func (s *state) fallbackPicker(c *ui.Context, p *theme.Palette) {
	a := s.a
	ui.Text(c, locales.SearchFallbackLabel()).FontSize(12.5).TextColor(p.Muted).SingleLine().Shrink(0)
	label := s.fallbackLabel()
	bg, hover := p.Field, p.Line
	if p.Dark {
		bg, hover = p.RowSel, p.SideSel
	}
	btn := ui.ButtonBase(c.Key("eng-fallback")).Height(28).Padding(0, 8, 0, 11).Radius(7).Gap(6).
		AlignItems(ui.Center).Background(bg).TextColor(p.Text).Cursor(ui.CursorPointer).
		Label(locales.SearchFallbackLabel()).Tooltip(locales.SearchFallbackLabel()).Shrink(0)
	if btn.Hovered() || s.eng.fallbackOpen {
		btn.Background(hover)
	}
	btn.Children(func() {
		ui.Text(c, label).FontSize(12.5).MaxWidth(160).SingleLine()
		ui.Icon(c, theme.IconChevronDown).FontSize(11).TextColor(p.Muted)
	})
	cur := a.Settings.SearchFallback
	btn.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item(locales.SearchFallbackNone()).Radio(cur == model.SearchFallbackNone).Chosen() {
			a.SetSearchFallback(model.SearchFallbackNone)
		}
		if m.Item(locales.SearchFallbackFirst()).Radio(cur == "").Chosen() {
			a.SetSearchFallback("")
		}
		engines := a.Engines()
		if len(engines) > 0 {
			m.Separator()
		}
		for _, b := range engines {
			if m.Item(b.Title).ID("fb-" + b.ID).Radio(cur == b.ID).Chosen() {
				a.SetSearchFallback(b.ID)
			}
		}
	}, ui.PopoverMenuButtonOptions{
		Open: &s.eng.fallbackOpen,
		At:   ui.AnchorBottomEnd,
		Self: ui.AnchorTopEnd,
		Panel: func(panel ui.Element) {
			panel.Background(p.Surface).Border(1, p.Line).Radius(10).Padding(5)
		},
		Item: func(item ui.Element) { item.MinHeight(29).PaddingX(10).Radius(6) },
	})
}

func (s *state) engineList(c *ui.Context, p *theme.Palette, all, shown []*model.Bookmark, cur *model.Bookmark) {
	a := s.a
	e := &s.eng
	ui.Column(c).Width(232).Shrink(0).FillHeight().Background(p.Bg).Children(func() {
		ui.Row(c).FillWidth().Padding(12, 10, 8, 12).Gap(6).AlignItems(ui.Center).Children(func() {
			inBg := p.Surface
			if p.Dark {
				inBg = p.Field
			}
			ui.TextInput(c.Key("eng-filter"), &e.query).Height(28).Padding(0, 9).Radius(7).
				Background(inBg).Border(1, p.Line.Mix(p.Muted, 0.25)).Grow(1).MinWidth(0).
				Placeholder(locales.SearchFilterPlaceholder()).Label(locales.SearchFilterPlaceholder())
			add := ui.ButtonBase(c.Key("eng-add")).Size(28, 28).Radius(7).Center().Shrink(0).
				Label(locales.SearchAddSource()).Tooltip(locales.SearchAddSource()).
				TextColor(p.Text2).Cursor(ui.CursorPointer)
			if add.Hovered() {
				add.Background(p.Hover).TextColor(p.Text)
			}
			add.Children(func() { ui.Icon(c, theme.IconPlus).FontSize(14) })
			if add.Clicked() {
				e.query = ""
				s.pickEngine(newEngineID, cur)
			}
		})

		widget.AutoScrollbar(c, ui.Scroll(c.Key("eng-list"))).Grow(1).MinHeight(0).FillWidth().Padding(0, 8, 8, 8).Children(func() {
			ui.Column(c).FillWidth().Gap(1).FocusGroup(ui.Vertical).Children(func() {
				for _, b := range shown {
					s.engineListRow(c, p, b, cur)
				}
				if e.sel == newEngineID {
					s.engineDraftRow(c, p)
				}
				if len(shown) == 0 && len(all) > 0 && e.sel != newEngineID {
					ui.Column(c).FillWidth().Padding(24, 8).Center().Gap(10).Children(func() {
						ui.Text(c, locales.SearchNoMatch()).FontSize(12.5).TextColor(p.Muted).SingleLine()
						if btnSecondaryCompact(c, p, locales.SearchClearFilter()).Clicked() {
							e.query = ""
						}
					})
				}
			})
		})

		ui.Box(c).Height(1).FillWidth().Background(p.Line)
		show := a.Settings.ShowTemplatesInList
		ui.Row(c).FillWidth().Padding(10, 14).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.SearchShowInList()).FontSize(12.5).TextColor(p.Text2).Grow(1).MinWidth(0).SingleLine()
			if ui.Switch(c.Key("eng-show-list"), &show).Label(locales.SearchShowInList()).Changed() {
				a.SetShowTemplatesInList(show)
			}
		})
	})
}

func (s *state) engineListRow(c *ui.Context, p *theme.Palette, b *model.Bookmark, cur *model.Bookmark) {
	a := s.a
	on := s.eng.sel == b.ID
	row := ui.ButtonBase(c.Key("eng-row-"+b.ID)).Row().Height(34).FillWidth().Padding(0, 8).Radius(7).
		Gap(9).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(b.Title)
	if on {
		row.Background(p.SideSel)
	} else if row.Hovered() {
		row.Background(p.Hover)
	}
	textColor := p.Text
	if b.SearchOff {
		textColor = p.Muted
	}
	row.Children(func() {
		tile := theme.Tile(c, b.Icon, a.Store.IconPath(b.Icon), 20)
		if b.SearchOff {
			tile.Opacity(0.45)
		}
		ui.Text(c, b.Title).FontSize(13).TextColor(textColor).Grow(1).MinWidth(0).SingleLine()
		if b.SearchOff {
			ui.Text(c, locales.SearchUnlistedTag()).FontSize(11).TextColor(p.Muted).Shrink(0).SingleLine()
		} else if len(b.Keywords) > 0 {
			ui.Row(c).Padding(1, 5).Radius(5).Background(p.AccentBg).Shrink(0).Children(func() {
				ui.Text(c, b.Keywords[0]).FontSize(11).TextColor(p.AccentText).MaxWidth(64).SingleLine()
			})
		}
	})
	if on && s.eng.reveal {
		s.eng.reveal = false
		row.ScrollIntoView()
	}
	if row.Clicked() {
		s.pickEngine(b.ID, cur)
	}
}

func (s *state) engineDraftRow(c *ui.Context, p *theme.Palette) {
	title := strings.TrimSpace(s.eng.title)
	if title == "" {
		title = locales.SearchNewSource()
	}
	row := ui.Row(c.Key("eng-row-new")).Height(34).FillWidth().Padding(0, 8).Radius(7).Gap(9).
		AlignItems(ui.Center).Background(p.SideSel)
	row.Children(func() {
		ui.Row(c).Size(20, 20).Radius(5).Background(p.Field).Center().Shrink(0).Children(func() {
			ui.Icon(c, theme.IconPlus).FontSize(11).TextColor(p.Muted)
		})
		ui.Text(c, title).FontSize(13).TextColor(p.Text).Grow(1).MinWidth(0).SingleLine()
	})
	if s.eng.reveal {
		s.eng.reveal = false
		row.ScrollIntoView()
	}
}

func (s *state) engineDetail(c *ui.Context, p *theme.Palette, all []*model.Bookmark, cur *model.Bookmark) {
	a := s.a
	e := &s.eng
	isNew := e.sel == newEngineID

	// Header: icon, name, status, order, listed switch.
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
		if cur != nil {
			theme.Tile(c, cur.Icon, a.Store.IconPath(cur.Icon), 40)
		} else {
			ui.Row(c).Size(40, 40).Radius(11).Background(p.Field).Center().Shrink(0).Children(func() {
				ui.Icon(c, theme.IconSearch).FontSize(17).TextColor(p.Muted)
			})
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			title := strings.TrimSpace(e.title)
			if cur != nil && !e.dirty(cur) {
				title = cur.Title
			}
			if title == "" {
				title = locales.SearchNewSource()
			}
			widget.Title(c, p, title, 16).SingleLine()
			if cur != nil {
				idx := slices.Index(all, cur) + 1
				status := locales.SearchStatusListed(strconv.Itoa(idx))
				if cur.SearchOff {
					status = locales.SearchStatusUnlisted(strconv.Itoa(idx))
				}
				ui.Text(c, status).FontSize(12).TextColor(p.Muted).SingleLine()
			}
		})
		if cur != nil {
			idx := slices.Index(all, cur)
			id := cur.ID
			engineMoveBtn(c.Key("eng-up-"+id), p, theme.IconChevronUp, locales.ActionMoveUp(), idx <= 0).
				OnClick(func() { a.MoveEngine(id, -1) })
			engineMoveBtn(c.Key("eng-down-"+id), p, theme.IconChevronDown, locales.ActionMoveDown(), idx >= len(all)-1).
				OnClick(func() { a.MoveEngine(id, 1) })
		}
	})
	if cur != nil {
		card(c, p, func() {
			visible := !cur.SearchOff
			id := cur.ID
			settingRow(c, p, locales.SearchListed(), func() {
				ui.Switch(c.Key("eng-vis-"+id), &visible).Label(locales.SearchListed()).OnChange(func() {
					a.SetEngineVisible(id, visible)
				})
			})
		})
	}

	// Editor.
	card(c, p, func() {
		ui.Column(c).FillWidth().Padding(14, 16).Gap(12).Children(func() {
			engineField(c, p, "eng-title", locales.SearchFieldName(), &e.title, locales.SearchNewSource())
			engineField(c, p, "eng-kws", locales.SearchFieldKeywords(), &e.kws, "")
			engineField(c, p, "eng-url", locales.SearchFieldURL(), &e.url, "https://example.com/search?q="+locales.SearchMark())
			if !app.HasTemplateMark(e.url) {
				if sp, ok := app.DetectSearchParam(strings.TrimSpace(e.url)); ok {
					val, err := url.QueryUnescape(sp.Value)
					if err != nil {
						val = sp.Value
					}
					if btnSecondaryCompact(c, p, locales.SearchDetectReplace(val)).Clicked() {
						e.url = sp.Pre + locales.SearchMark() + sp.Post
						e.err = ""
					}
				}
			}
			if e.err != "" {
				ui.Text(c, e.err).FontSize(12).TextColor(p.Danger).Wrap()
			}
			dirty := e.dirty(cur)
			if dirty || isNew {
				ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
					if btnSecondary(c, p, locales.ActionCancel()).Clicked() {
						if isNew {
							e.sel = ""
						}
						e.loadedFor = ""
						e.err = ""
					}
					if btnPrimary(c, p, locales.ActionSave()).Clicked() {
						s.saveEngine()
					}
				})
			}
		})
	})

	// Try it.
	target := ""
	if u := app.NormalizeTemplateURL(e.url); strings.Contains(u, "{query}") && strings.TrimSpace(e.try) != "" {
		target = app.FillTemplate(u, e.try)
	}
	card(c, p, func() {
		ui.Column(c).FillWidth().Padding(14, 16).Gap(10).Children(func() {
			ui.Text(c, locales.SearchTry()).FontSize(13).FontWeight(500).TextColor(p.Text).SingleLine()
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				inBg := p.Surface
				if p.Dark {
					inBg = p.Bg
				}
				in := ui.TextInput(c.Key("eng-try"), &e.try).Height(30).Padding(0, 9).Radius(8).
					Background(inBg).Border(1, p.Line.Mix(p.Muted, 0.25)).Grow(1).MinWidth(0).
					Placeholder(locales.SearchTryPlaceholder()).Label(locales.SearchTry())
				open := btnPrimary(c, p, locales.ActionOpen()).Disabled(target == "")
				if target != "" && (open.Clicked() || in.Submitted()) {
					if err := a.OpenURL(target); err != nil {
						a.SayErr(err.Error(), "", nil)
					}
				}
			})
			if target != "" {
				ui.Text(c, target).FontSize(11.5).TextColor(p.Text2).Wrap().Selectable()
			}
		})
	})

	// Trigger hint and delete.
	if cur != nil {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			hint := locales.SearchTriggerNone()
			if len(cur.Keywords) > 0 {
				hint = locales.SearchTriggerTip(cur.Keywords[0])
			}
			ui.Text(c, hint).FontSize(12).TextColor(p.Muted).Grow(1).MinWidth(0).Wrap()
			if btnDanger(c, p, locales.SearchDelete()).Clicked() {
				idx := slices.Index(all, cur)
				next := ""
				if idx+1 < len(all) {
					next = all[idx+1].ID
				} else if idx > 0 {
					next = all[idx-1].ID
				}
				a.Delete(cur.ID)
				e.sel = next
				e.loadedFor = ""
			}
		})
	}
}

func engineField(c *ui.Context, p *theme.Palette, key, label string, val *string, placeholder string) {
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(p.Text2).SingleLine()
		inBg := p.Surface
		if p.Dark {
			inBg = p.Bg
		}
		ui.TextInput(c.Key(key), val).Height(30).Padding(0, 9).Radius(8).
			Background(inBg).Border(1, p.Line.Mix(p.Muted, 0.25)).FillWidth().
			Placeholder(placeholder).Label(label)
	})
}

func engineMoveBtn(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, disabled bool) ui.Element {
	b := ui.ButtonBase(c).Size(28, 28).Radius(7).Center().Shrink(0).
		Label(label).Tooltip(label).Disabled(disabled)
	if disabled {
		b.TextColor(p.Muted.Alpha(0.35))
	} else {
		b.TextColor(p.Text2).Cursor(ui.CursorPointer)
		if b.Hovered() {
			b.Background(p.Hover).TextColor(p.Text)
		}
	}
	b.Children(func() {
		ui.Icon(c, icon).FontSize(13)
	})
	return b
}
