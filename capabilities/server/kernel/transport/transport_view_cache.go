package transport

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

type ProtocolSurface = protocol.ActiveProtocolSurface

type ViewCache struct {
	mu        sync.RWMutex
	gen       uint64
	entry     map[string]*viewEntry
	order     []string
	bodyBytes int
	surface   *ProtocolSurface
	manifests map[string]platform.Manifest
	live      map[string]*liveView
	prevLive  map[string]*liveView
	flights   map[string]*viewFlight
}

type viewFlight struct {
	ready chan struct{}
	body  *viewBody
	err   error
}

const (
	maxViewEntries   = 256
	maxViewBodyBytes = 32 << 20
)

func Rights(m platform.Member) string {
	norm := platform.Member{
		ID:                m.ID,
		Tenant:            m.Tenant,
		Agent:             m.Agent,
		AIContext:         m.AIContext,
		Roles:             m.Roles,
		Grants:            m.Grants,
		Scopes:            m.Scopes,
		Markings:          m.Markings,
		Declassifications: m.Declassifications,
	}
	if !m.Active() {
		norm.Status = platform.MemberSuspended
	}
	raw, _ := json.Marshal(norm)
	var b strings.Builder
	b.Grow(len(raw) + 4)
	if m.AIContext {
		b.WriteByte('1')
	} else {
		b.WriteByte('0')
	}
	if m.IsAI() {
		b.WriteByte('1')
	} else {
		b.WriteByte('0')
	}
	b.Write(raw)
	return b.String()
}

func writeSortedSet(b *strings.Builder, values []string) {
	if len(values) == 0 {
		return
	}
	cp := slices.Clone(values)
	slices.Sort(cp)
	for _, v := range slices.Compact(cp) {
		writeLenStr(b, v)
	}
}

func writeLenStr(b *strings.Builder, s string) {
	b.WriteString(strconv.Itoa(len(s)))
	b.WriteByte(':')
	b.WriteString(s)
}

func SurfaceRights(m platform.Member, includeIdentity bool) string {
	if includeIdentity {
		return Rights(m)
	}
	var b strings.Builder
	b.Grow(160)
	b.WriteString("s:")
	writeLenStr(&b, m.Tenant)
	b.WriteByte('|')
	for _, flag := range []bool{m.ID != "", m.AIContext, m.Agent, m.IsAI(), m.Active()} {
		if flag {
			b.WriteByte('1')
		} else {
			b.WriteByte('0')
		}
	}
	b.WriteByte('|')
	if len(m.Roles) > 0 {
		for _, app := range slices.Sorted(maps.Keys(m.Roles)) {
			if role := m.Roles[app]; role != "" {
				writeLenStr(&b, app)
				writeLenStr(&b, role)
			}
		}
	}
	b.WriteByte('|')
	if len(m.Grants) > 0 {
		seen := make([]string, 0, len(m.Grants))
		for _, g := range m.Grants {
			if g.App == "" && g.Role == "" {
				continue
			}
			pFlag := "0"
			if strings.HasPrefix(g.By, "project:") {
				pFlag = "1"
			}
			pair := strconv.Itoa(len(g.App)) + ":" + g.App + strconv.Itoa(len(g.Role)) + ":" + g.Role + pFlag
			if !slices.Contains(seen, pair) {
				seen = append(seen, pair)
				b.WriteString(pair)
			}
		}
	}
	b.WriteByte('|')
	if m.Scopes != nil {
		b.WriteByte('[')
		writeSortedSet(&b, m.Scopes)
	}
	b.WriteByte('|')
	writeSortedSet(&b, m.Markings)
	b.WriteByte('|')
	writeSortedSet(&b, m.Declassifications)
	return b.String()
}

func entryBodyBytes(e *viewEntry) int {
	if e == nil {
		return 0
	}
	total := 0
	for _, body := range e.bodies {
		total += len(body.plain)
	}
	return total
}

func (c *ViewCache) settle(gen uint64) bool {
	if c.gen == gen {
		return true
	}
	c.gen, c.entry, c.order, c.bodyBytes, c.surface, c.manifests = gen, nil, nil, 0, nil, nil
	return false
}

func (c *ViewCache) evictOneLocked() {
	for len(c.order) > 0 {
		oldest := c.order[0]
		c.order[0] = ""
		c.order = c.order[1:]
		if len(c.order)*2 < cap(c.order) && cap(c.order) > 64 {
			c.order = slices.Clone(c.order)
		}
		if removed := c.entry[oldest]; removed != nil {
			c.bodyBytes = max(0, c.bodyBytes-entryBodyBytes(removed))
			delete(c.entry, oldest)
			return
		}
	}
	clear(c.entry)
	c.bodyBytes = 0
}

func (c *ViewCache) store(gen uint64, key string, value func(*viewEntry)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen == 0 {
		return
	}
	c.settle(gen)
	if c.entry == nil {
		c.entry = map[string]*viewEntry{}
	}
	e, existed := c.entry[key]
	if !existed {
		for len(c.entry) >= maxViewEntries {
			c.evictOneLocked()
		}
		e = &viewEntry{}
		c.entry[key] = e
		c.order = append(c.order, key)
	}
	before := entryBodyBytes(e)
	value(e)
	after := entryBodyBytes(e)
	if after > maxViewBodyBytes {
		e.bodies = nil
		after = 0
	}
	c.bodyBytes += after - before
	for c.bodyBytes > maxViewBodyBytes && len(c.order) > 1 {
		if c.order[0] == key {
			break
		}
		c.evictOneLocked()
	}
}

func (c *ViewCache) withEntry(gen uint64, key string, fn func(*viewEntry)) {
	c.mu.RLock()
	if c.gen == gen {
		if e := c.entry[key]; e != nil {
			fn(e)
		}
		c.mu.RUnlock()
		return
	}
	c.mu.RUnlock()
	c.mu.Lock()
	c.settle(gen)
	c.mu.Unlock()
}

func (c *ViewCache) Surface(gen uint64, build func() *ProtocolSurface) *ProtocolSurface {
	c.mu.RLock()
	if c.gen == gen && c.surface != nil {
		s := c.surface
		c.mu.RUnlock()
		return s
	}
	c.mu.RUnlock()
	built := build()
	if gen == 0 || built == nil {
		return built
	}
	c.mu.Lock()
	if c.gen == 0 {
		c.gen = gen
	}
	if c.settle(gen) || c.surface == nil {
		if c.surface == nil {
			c.surface = built
		}
		out := c.surface
		c.mu.Unlock()
		return out
	}
	c.mu.Unlock()
	return built
}

func (c *ViewCache) ModelTools(gen uint64, key string) (out protocol.ModelToolCatalog, ok bool) {
	c.withEntry(gen, key, func(e *viewEntry) {
		if e.modelTools != nil {
			out, ok = *e.modelTools, true
		}
	})
	return out, ok
}

func (c *ViewCache) StoreModelTools(gen uint64, key string, value protocol.ModelToolCatalog) {
	cp := value
	c.store(gen, key, func(e *viewEntry) { e.modelTools = &cp })
}

func (c *ViewCache) Catalog(gen uint64, key string) (out []platform.Action, ok bool) {
	c.withEntry(gen, key, func(e *viewEntry) {
		if e.catalog != nil {
			out, ok = e.catalog, true
		}
	})
	return out, ok
}

func (c *ViewCache) StoreCatalog(gen uint64, key string, value []platform.Action) {
	c.store(gen, key, func(e *viewEntry) { e.catalog = value })
}

func (c *ViewCache) Entities(gen uint64, key string) (out []platform.RecordTypeInfo, ok bool) {
	c.withEntry(gen, key, func(e *viewEntry) {
		if e.entities != nil {
			out, ok = e.entities, true
		}
	})
	return out, ok
}

func (c *ViewCache) StoreEntities(gen uint64, key string, value []platform.RecordTypeInfo) {
	c.store(gen, key, func(e *viewEntry) { e.entities = value })
}

func (c *ViewCache) Definitions(gen uint64, key string) (out []platform.Definition, ok bool) {
	c.withEntry(gen, key, func(e *viewEntry) {
		if e.definitions != nil {
			out, ok = e.definitions, true
		}
	})
	return out, ok
}

func (c *ViewCache) StoreDefinitions(gen uint64, key string, value []platform.Definition) {
	c.store(gen, key, func(e *viewEntry) { e.definitions = value })
}

func (c *ViewCache) body(gen uint64, key, bodyKey string) (out *viewBody, ok bool) {
	c.withEntry(gen, key, func(e *viewEntry) {
		if e.bodies != nil {
			out, ok = e.bodies[bodyKey]
		}
	})
	return out, ok
}

func (c *ViewCache) putBody(gen uint64, key, bodyKey string, body *viewBody) {
	c.store(gen, key, func(e *viewEntry) {
		if e.bodies == nil {
			e.bodies = map[string]*viewBody{}
		}
		e.bodies[bodyKey] = body
	})
}

func (c *ViewCache) ManifestOf(a platform.Service, gen uint64) platform.Manifest {
	if c == nil || gen == 0 {
		return a.Manifest()
	}
	auth := a.Authority()
	if auth == nil || auth.ID() == "" {
		return a.Manifest()
	}
	id := auth.ID()
	c.mu.RLock()
	if c.gen == gen {
		if m, ok := c.manifests[id]; ok {
			c.mu.RUnlock()
			return m
		}
	}
	c.mu.RUnlock()
	m := a.Manifest()
	c.mu.Lock()
	if c.gen == 0 {
		c.gen = gen
	}
	if c.settle(gen) {
		if c.manifests == nil {
			c.manifests = make(map[string]platform.Manifest, 16)
		}
		c.manifests[id] = m
	}
	c.mu.Unlock()
	return m
}

type viewBody struct {
	plain []byte
	etag  string
	once  sync.Once
	gz    []byte
	gzLen atomic.Int64
}

type liveView struct {
	ready  chan struct{}
	result liveResult
}

func (c *ViewCache) liveSnapshot(key string, build func() liveResult) liveResult {
	c.mu.RLock()
	saved := c.live[key]
	if saved == nil {
		saved = c.prevLive[key]
	}
	c.mu.RUnlock()
	if saved != nil {
		<-saved.ready
		return saved.result
	}
	c.mu.Lock()
	if saved = c.live[key]; saved == nil {
		saved = c.prevLive[key]
	}
	if saved != nil {
		c.mu.Unlock()
		<-saved.ready
		return saved.result
	}
	if len(c.live) >= 32 {
		c.prevLive, c.live = c.live, make(map[string]*liveView, 32)
	} else if c.live == nil {
		c.live = make(map[string]*liveView, 32)
	}
	saved = &liveView{ready: make(chan struct{})}
	c.live[key] = saved
	c.mu.Unlock()

	saved.result = build()
	if len(saved.result.raw) > 2<<20 {
		c.mu.Lock()
		if c.live[key] == saved {
			delete(c.live, key)
		}
		c.mu.Unlock()
	}
	close(saved.ready)
	return saved.result
}

func (b *viewBody) compressed() []byte {
	b.once.Do(func() {
		var buf bytes.Buffer
		writer, _ := gzip.NewWriterLevel(&buf, 6)
		_, _ = writer.Write(b.plain)
		_ = writer.Close()
		b.gz = buf.Bytes()
		b.gzLen.Store(int64(len(b.gz)))
	})
	return b.gz
}

type viewEntry struct {
	entities    []platform.RecordTypeInfo
	catalog     []platform.Action
	definitions []platform.Definition
	modelTools  *protocol.ModelToolCatalog
	bodies      map[string]*viewBody
}

func (c *ViewCache) cachedView(gen uint64, key, kind, lang string, source func() (any, error), translate func(any, string) any) (*viewBody, error) {
	bodyKey := kind + ":" + lang
	if body, ok := c.body(gen, key, bodyKey); ok {
		return body, nil
	}
	flightKey := strconv.FormatUint(gen, 10) + "\x00" + key + "\x00" + bodyKey
	c.mu.Lock()
	if c.gen == gen {
		if e := c.entry[key]; e != nil && e.bodies != nil {
			if body, ok := e.bodies[bodyKey]; ok {
				c.mu.Unlock()
				return body, nil
			}
		}
	}
	if existing := c.flights[flightKey]; existing != nil {
		c.mu.Unlock()
		<-existing.ready
		return existing.body, existing.err
	}
	flight := &viewFlight{ready: make(chan struct{})}
	if c.flights == nil {
		c.flights = map[string]*viewFlight{}
	}
	c.flights[flightKey] = flight
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.flights, flightKey)
		c.mu.Unlock()
		close(flight.ready)
	}()

	value, err := source()
	if err != nil {
		flight.err = err
		return nil, err
	}
	if lang != "" {
		value = translate(value, lang)
	}
	plain, err := json.Marshal(value)
	if err != nil {
		flight.err = err
		return nil, err
	}
	sum := sha256.Sum256(plain)
	body := &viewBody{plain: plain, etag: `"` + hex.EncodeToString(sum[:16]) + `"`}
	c.putBody(gen, key, bodyKey, body)
	flight.body = body
	return body, nil
}

func (c *ViewCache) WriteView(gen uint64, key, kind, lang string, w http.ResponseWriter, r *http.Request, source func() (any, error), translate func(any, string) any) error {
	body, err := c.cachedView(gen, key, kind, lang, source, translate)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
	w.Header().Set("ETag", body.etag)
	if match := r.Header.Get("If-None-Match"); match != "" && contentTypeMatches(match, body.etag) {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	switch noCompression := w.(type) {
	case interface{ NoCompression() }:
		noCompression.NoCompression()
	}
	if AcceptsGzip(r) {
		compressed := body.compressed()
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", itoa(len(compressed)))
		_, _ = w.Write(compressed)
		return nil
	}
	w.Header().Set("Content-Length", itoa(len(body.plain)))
	_, _ = w.Write(body.plain)
	return nil
}

func contentTypeMatches(header, etag string) bool {
	for _, candidate := range bytes.Split([]byte(header), []byte(",")) {
		if bytes.Equal(bytes.TrimSpace(candidate), []byte(etag)) {
			return true
		}
	}
	return false
}

func MixViewEpoch(defs, resources, words, access uint64) uint64 {
	h := (defs*1099511628211 ^ resources) * 1099511628211
	h = (h ^ words) * 1099511628211
	return ((h ^ access) * 1099511628211) | 1
}

func AnswerLookup[T any](w http.ResponseWriter, status int, value *T, err error, missing string) {
	if err == nil && value == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		raw, _ := json.Marshal(map[string]string{"error": missing})
		_, _ = w.Write(raw)
		return
	}
	AnswerOr(w, status, value, err)
}

func (c *ViewCache) WriteNamedView(
	gen uint64, key, kind, lang string, w http.ResponseWriter, r *http.Request,
	entities func() any, catalog func() any, definitions func() ([]platform.Definition, error),
	translate func(any, string) any,
) error {
	cacheKind := kind
	var assetKind platform.AssetKind
	if kind == "definitions" {
		assetKind = platform.AssetKind(r.URL.Query().Get("kind"))
		if assetKind != "" {
			if err := (platform.AssetRef{App: "build", Kind: assetKind, Name: "definition"}).Check(); err != nil {
				http.Error(w, "Unknown asset kind", http.StatusBadRequest)
				return nil
			}
			cacheKind += ":" + string(assetKind)
		}
	}
	return c.WriteView(gen, key, cacheKind, lang, w, r, func() (any, error) {
		switch kind {
		case "entities":
			return entities(), nil
		case "catalog":
			return catalog(), nil
		case "definitions":
			items, err := definitions()
			if err != nil || assetKind == "" {
				return items, err
			}
			selected := make([]platform.Definition, 0)
			for _, item := range items {
				if item.Ref.Kind == assetKind {
					selected = append(selected, item)
				}
			}
			return selected, nil
		}
		return nil, nil
	}, translate)
}
