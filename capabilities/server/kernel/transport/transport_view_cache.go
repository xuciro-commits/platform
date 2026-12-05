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
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

type ProtocolSurface = protocol.ActiveProtocolSurface

type ViewCache struct {
	mu        sync.Mutex
	gen       uint64
	entry     map[string]*viewEntry
	order     []string
	bodyBytes int
	surface   *ProtocolSurface
	live      map[string]*liveView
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
		scopes := slices.Clone(m.Scopes)
		slices.Sort(scopes)
		for _, sc := range slices.Compact(scopes) {
			writeLenStr(&b, sc)
		}
	}
	b.WriteByte('|')
	if len(m.Markings) > 0 {
		mks := slices.Clone(m.Markings)
		slices.Sort(mks)
		for _, mk := range slices.Compact(mks) {
			writeLenStr(&b, mk)
		}
	}
	b.WriteByte('|')
	if len(m.Declassifications) > 0 {
		dc := slices.Clone(m.Declassifications)
		slices.Sort(dc)
		for _, mk := range slices.Compact(dc) {
			writeLenStr(&b, mk)
		}
	}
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
	c.gen, c.entry, c.order, c.bodyBytes, c.surface = gen, nil, nil, 0, nil
	return false
}

func (c *ViewCache) evictOneLocked() {
	if len(c.order) == 0 {
		c.entry, c.bodyBytes = map[string]*viewEntry{}, 0
		return
	}
	oldest := c.order[0]
	c.order = c.order[1:]
	if removed := c.entry[oldest]; removed != nil {
		c.bodyBytes = max(0, c.bodyBytes-entryBodyBytes(removed))
		delete(c.entry, oldest)
	}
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

func (c *ViewCache) Surface(gen uint64, build func() *ProtocolSurface) *ProtocolSurface {
	c.mu.Lock()
	if c.settle(gen) && c.surface != nil {
		s := c.surface
		c.mu.Unlock()
		return s
	}
	c.mu.Unlock()
	built := build()
	if gen == 0 || built == nil {
		return built
	}
	c.mu.Lock()
	c.settle(gen)
	if c.surface == nil {
		c.surface = built
	}
	out := c.surface
	c.mu.Unlock()
	return out
}

func (c *ViewCache) ModelTools(gen uint64, key string) (protocol.ModelToolCatalog, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.settle(gen) {
		return protocol.ModelToolCatalog{}, false
	}
	if e := c.entry[key]; e != nil && e.modelTools != nil {
		return *e.modelTools, true
	}
	return protocol.ModelToolCatalog{}, false
}

func (c *ViewCache) StoreModelTools(gen uint64, key string, value protocol.ModelToolCatalog) {
	cp := value
	c.store(gen, key, func(e *viewEntry) { e.modelTools = &cp })
}

func (c *ViewCache) Catalog(gen uint64, key string) ([]platform.Action, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.settle(gen) {
		return nil, false
	}
	if e := c.entry[key]; e != nil && e.catalog != nil {
		return e.catalog, true
	}
	return nil, false
}

func (c *ViewCache) StoreCatalog(gen uint64, key string, value []platform.Action) {
	c.store(gen, key, func(e *viewEntry) { e.catalog = value })
}

func (c *ViewCache) Entities(gen uint64, key string) ([]platform.RecordTypeInfo, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.settle(gen) {
		return nil, false
	}
	if e := c.entry[key]; e != nil && e.entities != nil {
		return e.entities, true
	}
	return nil, false
}

func (c *ViewCache) StoreEntities(gen uint64, key string, value []platform.RecordTypeInfo) {
	c.store(gen, key, func(e *viewEntry) { e.entities = value })
}

func (c *ViewCache) Definitions(gen uint64, key string) ([]platform.Definition, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.settle(gen) {
		return nil, false
	}
	if e := c.entry[key]; e != nil && e.definitions != nil {
		return e.definitions, true
	}
	return nil, false
}

func (c *ViewCache) StoreDefinitions(gen uint64, key string, value []platform.Definition) {
	c.store(gen, key, func(e *viewEntry) { e.definitions = value })
}

func (c *ViewCache) body(gen uint64, key, bodyKey string) (*viewBody, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.settle(gen) {
		return nil, false
	}
	if e := c.entry[key]; e != nil && e.bodies != nil {
		if body, ok := e.bodies[bodyKey]; ok {
			return body, true
		}
	}
	return nil, false
}

func (c *ViewCache) putBody(gen uint64, key, bodyKey string, body *viewBody) {
	c.store(gen, key, func(e *viewEntry) {
		if e.bodies == nil {
			e.bodies = map[string]*viewBody{}
		}
		e.bodies[bodyKey] = body
	})
}

var manifestCache sync.Map

type manifestEntry struct {
	gen      uint64
	manifest platform.Manifest
}

var manifestCacheSize atomic.Int64

func ManifestOf(a platform.Service, gen uint64) platform.Manifest {
	if key := reflect.ValueOf(a); !key.IsValid() || !key.Type().Comparable() {
		return a.Manifest()
	}
	if entry, ok := manifestCache.Load(a); ok {
		if cached := entry.(manifestEntry); cached.gen == gen {
			return cached.manifest
		}
	}
	manifest := a.Manifest()
	if manifestCacheSize.Add(1) > 512 {
		manifestCache.Range(func(key, _ any) bool { manifestCache.Delete(key); return true })
		manifestCacheSize.Store(1)
	}
	manifestCache.Store(a, manifestEntry{gen: gen, manifest: manifest})
	return manifest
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
	c.mu.Lock()
	if saved := c.live[key]; saved != nil {
		c.mu.Unlock()
		<-saved.ready
		return saved.result
	}
	if len(c.live) >= 32 {
		c.live = map[string]*liveView{}
	}
	saved := &liveView{ready: make(chan struct{})}
	if c.live == nil {
		c.live = map[string]*liveView{}
	}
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
