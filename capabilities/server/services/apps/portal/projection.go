package portal

import (
	"cmp"
	"context"
	"encoding/json"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type MediaEntry struct {
	Hash string
	Mime string
	Name string
}

type Compiled struct {
	TenantID     string
	Lang         string
	Active       bool
	Site         protocol.PublicPortalSiteView
	Pages        map[string]protocol.PublicPortalPageView
	PageOrder    []string
	DocsIndex    protocol.PublicPortalDocsIndexView
	Articles     map[string]protocol.PublicPortalArticleView
	PublicScopes map[string]protocol.PublicPortalArticleView
	Media        map[string]MediaEntry
}

type cacheKey struct {
	tenantID   string
	recordsGen uint64
	defsGen    uint64
	lang       string
}

type Cache struct {
	mu   sync.RWMutex
	cur  map[cacheKey]*Compiled
	prev map[cacheKey]*Compiled
}

func NewCache() *Cache {
	return &Cache{cur: map[cacheKey]*Compiled{}, prev: map[cacheKey]*Compiled{}}
}

func (c *Cache) GetOrBuild(tenantID string, recordsGen, defsGen uint64, lang string, store *records.Store) *Compiled {
	key := cacheKey{tenantID: tenantID, recordsGen: recordsGen, defsGen: defsGen, lang: lang}
	c.mu.RLock()
	if hit := c.cur[key]; hit != nil {
		c.mu.RUnlock()
		return hit
	}
	if hit := c.prev[key]; hit != nil {
		c.mu.RUnlock()
		return hit
	}
	c.mu.RUnlock()

	built := Build(tenantID, lang, store)
	c.mu.Lock()
	if len(c.cur) >= 64 {
		c.prev = c.cur
		c.cur = map[cacheKey]*Compiled{}
	}
	c.cur[key] = built
	c.mu.Unlock()
	return built
}

type dynamicRow struct {
	id        string
	archived  bool
	updatedAt time.Time
	values    map[string]any
	marked    bool
}

func extractRecordHeader(v any) (platform.Record, bool) {
	switch hdr := v.(type) {
	case platform.Record:
		return hdr, true
	default:
		return platform.Record{}, false
	}
}

func readDynamicRows(store *records.Store, typ string) []dynamicRow {
	if store == nil {
		return nil
	}
	store.Lock()
	defer store.Unlock()
	et := store.Type(typ)
	if et == nil {
		return nil
	}
	info := et.Info()
	rows := et.Rows().All()
	var out []dynamicRow
	for _, row := range rows {
		if row == nil || !row.Value.IsValid() {
			continue
		}
		v := row.Value
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				continue
			}
			v = v.Elem()
		}
		if v.Kind() != reflect.Struct || v.NumField() == 0 {
			continue
		}
		hdr, ok := extractRecordHeader(v.Field(0).Interface())
		if !ok {
			continue
		}
		vals := map[string]any{}
		marked := false
		for _, f := range info.Fields {
			if f.Markings != nil && f.Markings.Guarded() {
				marked = true
			}
			if len(f.Index) == 0 {
				continue
			}
			fv := v.FieldByIndex(f.Index)
			if !fv.IsValid() {
				continue
			}
			if fv.Kind() == reflect.Pointer {
				if fv.IsNil() {
					continue
				}
				fv = fv.Elem()
			}
			val := fv.Interface()
			vals[f.Name] = val
			if (f.Name == "markings" || f.Name == "protection" || f.Name == "guard") && hasNonEmptyValue(val) {
				marked = true
			}
		}
		if hasRecordMarkings(v) {
			marked = true
		}
		updatedAt := hdr.Changed.At
		if updatedAt.IsZero() {
			updatedAt = hdr.Created.At
		}
		out = append(out, dynamicRow{
			id:        hdr.ID,
			archived:  hdr.Archived,
			updatedAt: updatedAt,
			values:    vals,
			marked:    marked,
		})
	}
	return out
}

func countPublishedTypes(store *records.Store) int {
	if store == nil {
		return 0
	}
	store.Lock()
	defer store.Unlock()
	count := 0
	for _, et := range store.Types() {
		typ := et.Info().Type
		if strings.Contains(typ, ".") && !strings.HasPrefix(typ, "platform.") && !strings.HasPrefix(typ, "build.") && !strings.HasPrefix(typ, "work.") {
			count++
		}
	}
	return count
}

func hasRecordMarkings(v reflect.Value) bool {
	for _, name := range []string{"Markings", "Protection", "RecordMarkings"} {
		if f := v.FieldByName(name); f.IsValid() && hasNonEmptyValue(f.Interface()) {
			return true
		}
	}
	return false
}

func hasNonEmptyValue(v any) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x) != ""
	case []string:
		return len(x) > 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Map:
		return rv.Len() > 0
	}
	return false
}

func strVal(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if raw, ok := m[k]; ok && raw != nil {
			if s, ok := raw.(string); ok {
				if clean := strings.TrimSpace(s); clean != "" {
					return clean
				}
			}
		}
	}
	return ""
}

func strLang(m map[string]any, lang string, keys ...string) string {
	isZh := strings.HasPrefix(strings.ToLower(lang), "zh")
	for _, k := range keys {
		if isZh {
			if v := strVal(m, k+"zh"); v != "" {
				return v
			}
		} else {
			if v := strVal(m, k+"en"); v != "" {
				return v
			}
		}
		if v := strVal(m, k); v != "" {
			return v
		}
		if isZh {
			if v := strVal(m, k+"en"); v != "" {
				return v
			}
		} else {
			if v := strVal(m, k+"zh"); v != "" {
				return v
			}
		}
	}
	return ""
}

func boolVal(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		if raw, ok := m[k]; ok && raw != nil {
			if b, ok := raw.(bool); ok {
				return b
			}
		}
	}
	return false
}

func intVal(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if raw, ok := m[k]; ok && raw != nil {
			switch x := raw.(type) {
			case int:
				return x
			case int64:
				return int(x)
			case float64:
				return int(x)
			}
		}
	}
	return 0
}

func attachmentHash(v any) string {
	if v == nil {
		return ""
	}
	switch a := v.(type) {
	case platform.Attachment:
		return strings.TrimSpace(a.Item)
	case *platform.Attachment:
		if a != nil {
			return strings.TrimSpace(a.Item)
		}
	case map[string]any:
		return strVal(a, "item", "hash")
	case string:
		return strings.TrimSpace(a)
	}
	return ""
}

func safeStaticMediaPath(raw string) string {
	clean := strings.TrimSpace(raw)
	if !strings.HasPrefix(clean, "/media/") || strings.Contains(clean, "..") || strings.ContainsAny(clean, "?#\"'<>\\ ") {
		return ""
	}
	return clean
}

func mediaURLForHash(hash string) string {
	if hash == "" {
		return ""
	}
	return "/v1/public/portal/media/" + hash
}

func estimateReadingMinutes(body string) int {
	chars := utf8.RuneCountInString(strings.TrimSpace(body))
	if chars == 0 {
		return 1
	}
	return max(1, (chars+449)/450)
}

func collectMediaLookup(store *records.Store) map[string]MediaEntry {
	out := map[string]MediaEntry{}
	if store == nil {
		return out
	}
	store.Lock()
	defer store.Unlock()
	for _, set := range records.RowsOf[platform.MediaSet](store, platform.MediaSetType) {
		for _, item := range set.Items {
			if item.Hash != "" {
				out[item.Hash] = MediaEntry{Hash: item.Hash, Mime: item.ContentType, Name: item.Name}
			}
		}
	}
	for _, ver := range records.RowsOf[platform.MediaSetVersion](store, platform.MediaSetVersionType) {
		for _, item := range ver.Items {
			if item.Hash != "" {
				if _, exists := out[item.Hash]; !exists {
					out[item.Hash] = MediaEntry{Hash: item.Hash, Mime: item.ContentType, Name: item.Name}
				}
			}
		}
	}
	for _, file := range records.RowsOf[platform.File](store, platform.FileType) {
		if !file.Archived && file.Hash != "" {
			if _, exists := out[file.Hash]; !exists {
				out[file.Hash] = MediaEntry{Hash: file.Hash, Mime: file.ContentType, Name: file.Name}
			}
		}
	}
	return out
}

func Build(tenantID, lang string, rawStore *records.Store) *Compiled {
	out := &Compiled{
		TenantID:     tenantID,
		Lang:         lang,
		Pages:        map[string]protocol.PublicPortalPageView{},
		Articles:     map[string]protocol.PublicPortalArticleView{},
		PublicScopes: map[string]protocol.PublicPortalArticleView{},
		Media:        map[string]MediaEntry{},
	}
	if rawStore == nil {
		return out
	}
	rawStore.Lock()
	store := rawStore.ForkReadOnly()
	rawStore.Unlock()
	view, openErr := store.Current().Open(context.Background())
	if openErr != nil {
		return out
	}
	if view != nil {
		defer func() {
			store.Current().Detach()
			_ = view.Close()
		}()
	}

	allMedia := collectMediaLookup(store)
	allowHash := func(hash string) string {
		clean := strings.TrimSpace(hash)
		if clean == "" {
			return ""
		}
		entry, ok := allMedia[clean]
		if !ok {
			entry = MediaEntry{Hash: clean, Mime: "application/octet-stream", Name: clean}
		}
		out.Media[clean] = entry
		return mediaURLForHash(clean)
	}
	resolveMediaSlot := func(vals map[string]any, fileKey, pathKey string) string {
		if u := allowHash(attachmentHash(vals[fileKey])); u != "" {
			return u
		}
		return safeStaticMediaPath(strVal(vals, pathKey))
	}

	sites := readDynamicRows(store, protocol.PortalSiteType)
	var activeSite *dynamicRow
	for i := range sites {
		s := &sites[i]
		if s.archived || s.marked || strVal(s.values, "state") != "active" {
			continue
		}
		if activeSite == nil || s.id < activeSite.id {
			activeSite = s
		}
	}
	if activeSite == nil {
		return out
	}

	var navItems []protocol.PublicPortalNavItem
	type orderedNav struct {
		pos  int
		id   string
		item protocol.PublicPortalNavItem
	}
	var childNavs []orderedNav
	for _, nav := range readDynamicRows(store, protocol.PortalNavItemType) {
		if nav.archived || nav.marked || strVal(nav.values, "site") != activeSite.id {
			continue
		}
		label := strLang(nav.values, lang, "label", "title")
		href := strVal(nav.values, "href")
		if label == "" || href == "" {
			continue
		}
		childNavs = append(childNavs, orderedNav{
			pos: intVal(nav.values, "rowposition", "position", "sortorder"),
			id:  nav.id,
			item: protocol.PublicPortalNavItem{
				Label: label,
				Href:  href,
				Kind:  strVal(nav.values, "navkind", "kind"),
			},
		})
	}
	if len(childNavs) > 0 {
		slices.SortFunc(childNavs, func(a, b orderedNav) int {
			if a.pos != b.pos {
				return cmp.Compare(a.pos, b.pos)
			}
			return strings.Compare(a.id, b.id)
		})
		for _, n := range childNavs {
			navItems = append(navItems, n.item)
		}
	} else {
		navItems = parseNavItems(activeSite.values["navitems"])
	}

	out.Active = true
	latestUpdated := activeSite.updatedAt
	out.Site = protocol.PublicPortalSiteView{
		TenantID:        tenantID,
		SiteID:          activeSite.id,
		HostDomain:      strVal(activeSite.values, "hostdomain"),
		Title:           cmp.Or(strLang(activeSite.values, lang, "title", "name"), "Platform"),
		Tagline:         strLang(activeSite.values, lang, "tagline", "summary"),
		Announcement:    strLang(activeSite.values, lang, "announcement"),
		AnnouncementURL: strVal(activeSite.values, "announcementhref", "announcementurl"),
		DefaultPage:     cmp.Or(strVal(activeSite.values, "defaultpage"), "home"),
		DefaultDocSpace: strVal(activeSite.values, "defaultdocspace"),
		WebChatEnabled:  boolVal(activeSite.values, "webchatenabled"),
		SignupBundle:    strVal(activeSite.values, "signupbundle"),
		NavItems:        navItems,
		Language:        lang,
		Languages:       []string{"zh-CN", "en"},
		UpdatedAt:       activeSite.updatedAt,
	}

	assetsByID := map[string]dynamicRow{}
	for _, a := range readDynamicRows(store, protocol.PortalAssetType) {
		if !a.archived && !a.marked {
			assetsByID[a.id] = a
		}
	}
	resolveAsset := func(assetID string) *protocol.PublicPortalMediaRef {
		clean := strings.TrimSpace(assetID)
		if clean == "" {
			return nil
		}
		a, ok := assetsByID[clean]
		if !ok {
			return nil
		}
		ref := &protocol.PublicPortalMediaRef{
			AssetID:    a.id,
			Track:      strVal(a.values, "track"),
			Alt:        strLang(a.values, lang, "alt", "title"),
			Caption:    strLang(a.values, lang, "caption"),
			URL:        resolveMediaSlot(a.values, "file", "filepath"),
			LightURL:   resolveMediaSlot(a.values, "lightfile", "lightpath"),
			DarkURL:    resolveMediaSlot(a.values, "darkfile", "darkpath"),
			LightZhURL: resolveMediaSlot(a.values, "lightzhfile", "lightzhpath"),
			DarkZhURL:  resolveMediaSlot(a.values, "darkzhfile", "darkzhpath"),
			LightEnURL: resolveMediaSlot(a.values, "lightenfile", "lightenpath"),
			DarkEnURL:  resolveMediaSlot(a.values, "darkenfile", "darkenpath"),
		}
		if ref.URL == "" {
			ref.URL = cmp.Or(ref.LightURL, ref.LightZhURL, ref.LightEnURL, ref.DarkURL)
		}
		return ref
	}

	childItemsBySection := map[string][]protocol.PublicPortalSectionItem{}
	for _, it := range readDynamicRows(store, protocol.PortalSectionItemType) {
		if it.archived || it.marked {
			continue
		}
		secID := strVal(it.values, "section")
		if secID == "" {
			continue
		}
		if it.updatedAt.After(latestUpdated) {
			latestUpdated = it.updatedAt
		}
		updatedText := ""
		if !it.updatedAt.IsZero() {
			updatedText = it.updatedAt.UTC().Format(time.RFC3339)
		}
		childItemsBySection[secID] = append(childItemsBySection[secID], protocol.PublicPortalSectionItem{
			ID:          it.id,
			RowPosition: intVal(it.values, "rowposition", "position", "sortorder"),
			ItemKind:    strVal(it.values, "itemkind", "kind"),
			Title:       strLang(it.values, lang, "title"),
			Description: strLang(it.values, lang, "description", "body", "summary"),
			Badge:       strLang(it.values, lang, "badge"),
			Value:       strLang(it.values, lang, "value", "col1"),
			Col2:        strLang(it.values, lang, "col2"),
			Col3:        strLang(it.values, lang, "col3"),
			Tone:        strVal(it.values, "tone"),
			Code:        strVal(it.values, "code"),
			Language:    strVal(it.values, "codelanguage", "language"),
			Href:        strVal(it.values, "href"),
			Author:      strLang(it.values, lang, "author"),
			Role:        strLang(it.values, lang, "role"),
			VerifiedBy:  strLang(it.values, lang, "verifiedby"),
			SourceRef:   strVal(it.values, "sourceref", "refdeclaration"),
			UpdatedAt:   cmp.Or(strVal(it.values, "publisheddate"), updatedText),
			Media:       resolveAsset(strVal(it.values, "asset", "mediaasset")),
		})
	}
	for secID := range childItemsBySection {
		slices.SortFunc(childItemsBySection[secID], func(a, b protocol.PublicPortalSectionItem) int {
			if a.RowPosition != b.RowPosition {
				return cmp.Compare(a.RowPosition, b.RowPosition)
			}
			return strings.Compare(a.ID, b.ID)
		})
	}

	sectionsByPage := map[string][]protocol.PublicPortalSectionView{}
	for _, sec := range readDynamicRows(store, protocol.PortalSectionType) {
		if sec.archived || sec.marked {
			continue
		}
		pageID := strVal(sec.values, "page")
		if pageID == "" {
			continue
		}
		if sec.updatedAt.After(latestUpdated) {
			latestUpdated = sec.updatedAt
		}
		items := childItemsBySection[sec.id]
		if len(items) == 0 {
			items = parseSectionItems(sec.values["items"])
		}
		var matrixHeaders []string
		if rawHeaders := strLang(sec.values, lang, "matrixheaders"); rawHeaders != "" {
			for _, part := range strings.Split(rawHeaders, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					matrixHeaders = append(matrixHeaders, trimmed)
				}
			}
		}
		sectionsByPage[pageID] = append(sectionsByPage[pageID], protocol.PublicPortalSectionView{
			ID:                sec.id,
			RowPosition:       intVal(sec.values, "rowposition", "position"),
			Kind:              strVal(sec.values, "sectionkind", "kind"),
			Eyebrow:           strLang(sec.values, lang, "eyebrow"),
			Title:             strLang(sec.values, lang, "title"),
			Body:              strLang(sec.values, lang, "body", "summary"),
			CTAPrimaryLabel:   strLang(sec.values, lang, "ctaprimarylabel"),
			CTAPrimaryHref:    strVal(sec.values, "ctaprimaryhref"),
			CTASecondaryLabel: strLang(sec.values, lang, "ctasecondarylabel"),
			CTASecondaryHref:  strVal(sec.values, "ctasecondaryhref"),
			Code:              strVal(sec.values, "code"),
			CodeLanguage:      strVal(sec.values, "codelanguage"),
			CodeTitle:         strLang(sec.values, lang, "codetitle"),
			MatrixHeaders:     matrixHeaders,
			VerifiedBy:        strLang(sec.values, lang, "verifiedby"),
			SourceRef:         strVal(sec.values, "sourceref"),
			Media:             resolveAsset(strVal(sec.values, "asset", "mediaasset")),
			Items:             items,
			SandboxType:       strVal(sec.values, "sandboxtype"),
			SandboxColumns:    parseStringSlice(sec.values["sandboxcolumns"]),
			SandboxRows:       parseMapSlice(sec.values["sandboxrows"]),
		})
	}

	for _, pg := range readDynamicRows(store, protocol.PortalPageType) {
		if pg.archived || pg.marked || strVal(pg.values, "state") != "active" {
			continue
		}
		if pg.updatedAt.After(latestUpdated) {
			latestUpdated = pg.updatedAt
		}
		slug := cmp.Or(strVal(pg.values, "slug"), strings.ToLower(pg.id))
		secs := sectionsByPage[pg.id]
		slices.SortFunc(secs, func(a, b protocol.PublicPortalSectionView) int {
			if a.RowPosition != b.RowPosition {
				return cmp.Compare(a.RowPosition, b.RowPosition)
			}
			return strings.Compare(a.ID, b.ID)
		})
		hero := resolveAsset(strVal(pg.values, "heroasset"))
		ogURL := allowHash(attachmentHash(pg.values["ogimage"]))
		if ogURL == "" && hero != nil {
			ogURL = hero.URL
		}
		canonical := "/site/" + slug
		if slug == out.Site.DefaultPage {
			canonical = "/"
		}
		title := cmp.Or(strLang(pg.values, lang, "title"), slug)
		summary := strLang(pg.values, lang, "summary")
		pageView := protocol.PublicPortalPageView{
			TenantID:          tenantID,
			SiteID:            out.Site.SiteID,
			PageID:            pg.id,
			Slug:              slug,
			Title:             title,
			Summary:           summary,
			SEOTitle:          cmp.Or(strLang(pg.values, lang, "seotitle"), title),
			SEODescription:    cmp.Or(strLang(pg.values, lang, "seodescription"), summary),
			CanonicalPath:     canonical,
			OGImageURL:        ogURL,
			HeroAsset:         hero,
			CTAPrimaryLabel:   strLang(pg.values, lang, "ctaprimarylabel"),
			CTAPrimaryHref:    strVal(pg.values, "ctaprimaryhref"),
			CTASecondaryLabel: strLang(pg.values, lang, "ctasecondarylabel"),
			CTASecondaryHref:  strVal(pg.values, "ctasecondaryhref"),
			Sections:          secs,
			UpdatedAt:         pg.updatedAt,
		}
		out.Pages[slug] = pageView
		out.PageOrder = append(out.PageOrder, slug)
	}
	slices.Sort(out.PageOrder)

	spacesByID := map[string]protocol.PublicPortalDocSpaceView{}
	var spacesOrder []string
	for _, sp := range readDynamicRows(store, protocol.PortalDocSpaceType) {
		if sp.archived || sp.marked || strVal(sp.values, "audience") != "public" {
			continue
		}
		slug := cmp.Or(strVal(sp.values, "slug"), strings.ToLower(sp.id))
		spacesByID[sp.id] = protocol.PublicPortalDocSpaceView{
			ID:          sp.id,
			Slug:        slug,
			Title:       cmp.Or(strLang(sp.values, lang, "title", "name"), slug),
			Description: strLang(sp.values, lang, "description", "summary"),
			SortOrder:   intVal(sp.values, "sortorder", "position"),
			Articles:    []protocol.PublicPortalDocTreeItem{},
		}
		spacesOrder = append(spacesOrder, sp.id)
	}
	slices.SortFunc(spacesOrder, func(a, b string) int {
		sa, sb := spacesByID[a], spacesByID[b]
		if sa.SortOrder != sb.SortOrder {
			return cmp.Compare(sa.SortOrder, sb.SortOrder)
		}
		return strings.Compare(sa.Slug, sb.Slug)
	})

	articlesBySpace := map[string][]protocol.PublicPortalDocTreeItem{}
	for _, art := range readDynamicRows(store, protocol.PortalArticleType) {
		if art.archived || art.marked {
			continue
		}
		if strVal(art.values, "state") != "active" || strVal(art.values, "visibility") != "public" {
			continue
		}
		spaceID := strVal(art.values, "docspace")
		sp, ok := spacesByID[spaceID]
		if !ok {
			continue
		}
		if art.updatedAt.After(latestUpdated) {
			latestUpdated = art.updatedAt
		}
		slug := cmp.Or(strVal(art.values, "slug"), strings.ToLower(art.id))
		pdfURL := allowHash(attachmentHash(art.values["pdfattachment"]))
		body := strLang(art.values, lang, "body")
		view := protocol.PublicPortalArticleView{
			TenantID:       tenantID,
			ID:             art.id,
			SpaceID:        sp.ID,
			SpaceSlug:      sp.Slug,
			SpaceTitle:     sp.Title,
			Slug:           slug,
			Title:          cmp.Or(strLang(art.values, lang, "title"), slug),
			Summary:        strLang(art.values, lang, "summary"),
			Body:           body,
			RefDeclaration: strVal(art.values, "refdeclaration"),
			VerifiedBy:     strLang(art.values, lang, "verifiedby"),
			ReadingMinutes: estimateReadingMinutes(body),
			PDFURL:         pdfURL,
			UpdatedAt:      art.updatedAt,
		}
		key := sp.Slug + "/" + slug
		out.Articles[key] = view
		out.PublicScopes[protocol.PortalArticleType+"/"+art.id] = view
		articlesBySpace[sp.ID] = append(articlesBySpace[sp.ID], protocol.PublicPortalDocTreeItem{
			ID:        art.id,
			SpaceSlug: sp.Slug,
			Slug:      slug,
			Title:     view.Title,
			Summary:   view.Summary,
			ParentID:  strVal(art.values, "parent"),
			SortOrder: intVal(art.values, "sortorder", "position"),
		})
	}

	out.DocsIndex = protocol.PublicPortalDocsIndexView{
		TenantID:  tenantID,
		SiteID:    out.Site.SiteID,
		Spaces:    make([]protocol.PublicPortalDocSpaceView, 0, len(spacesOrder)),
		UpdatedAt: latestUpdated,
	}
	for _, spaceID := range spacesOrder {
		sp := spacesByID[spaceID]
		sp.Articles = buildDocTree(articlesBySpace[spaceID])
		out.DocsIndex.Spaces = append(out.DocsIndex.Spaces, sp)
	}
	out.Site.Telemetry = &protocol.PublicPortalTelemetry{
		SchemaEpoch:    1,
		PublishedTypes: countPublishedTypes(store),
		PublishedPages: len(out.Pages),
		PublicArticles: len(out.Articles),
		UpdatedAt:      latestUpdated,
	}
	return out
}

func buildDocTree(items []protocol.PublicPortalDocTreeItem) []protocol.PublicPortalDocTreeItem {
	slices.SortFunc(items, func(a, b protocol.PublicPortalDocTreeItem) int {
		if a.SortOrder != b.SortOrder {
			return cmp.Compare(a.SortOrder, b.SortOrder)
		}
		return strings.Compare(a.Slug, b.Slug)
	})
	byID := map[string]bool{}
	for _, it := range items {
		byID[it.ID] = true
	}
	children := map[string][]protocol.PublicPortalDocTreeItem{}
	var roots []protocol.PublicPortalDocTreeItem
	for _, it := range items {
		if it.ParentID != "" && byID[it.ParentID] && it.ParentID != it.ID {
			children[it.ParentID] = append(children[it.ParentID], it)
		} else {
			roots = append(roots, it)
		}
	}
	var attach func(list []protocol.PublicPortalDocTreeItem, depth int) []protocol.PublicPortalDocTreeItem
	attach = func(list []protocol.PublicPortalDocTreeItem, depth int) []protocol.PublicPortalDocTreeItem {
		if depth > 12 {
			return list
		}
		for i := range list {
			if kids := children[list[i].ID]; len(kids) > 0 {
				list[i].Children = attach(kids, depth+1)
			}
		}
		return list
	}
	return attach(roots, 0)
}

func (c *Compiled) PublicArticleAllowed(scope string) bool {
	if c == nil || !c.Active {
		return false
	}
	_, ok := c.PublicScopes[scope]
	return ok
}

func parseNavItems(raw any) []protocol.PublicPortalNavItem {
	out := []protocol.PublicPortalNavItem{}
	if raw == nil {
		return out
	}
	if s, ok := raw.(string); ok {
		_ = json.Unmarshal([]byte(s), &out)
		return out
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

func parseSectionItems(raw any) []protocol.PublicPortalSectionItem {
	var out []protocol.PublicPortalSectionItem
	if raw == nil {
		return out
	}
	if s, ok := raw.(string); ok {
		_ = json.Unmarshal([]byte(s), &out)
		return out
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

func parseStringSlice(raw any) []string {
	var out []string
	if raw == nil {
		return out
	}
	if s, ok := raw.(string); ok {
		if strings.HasPrefix(strings.TrimSpace(s), "[") {
			_ = json.Unmarshal([]byte(s), &out)
			return out
		}
		for _, part := range strings.Split(s, ",") {
			if clean := strings.TrimSpace(part); clean != "" {
				out = append(out, clean)
			}
		}
		return out
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

func parseMapSlice(raw any) []map[string]any {
	var out []map[string]any
	if raw == nil {
		return out
	}
	if s, ok := raw.(string); ok {
		_ = json.Unmarshal([]byte(s), &out)
		return out
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}
