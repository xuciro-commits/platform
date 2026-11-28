package monitoring

import (
	"cmp"
	"encoding/json"
	"maps"
	"platformserver/kernel/acceptedformat"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
	"reflect"
	"sync"
	"time"
)

type JournalSlice struct {
	At   time.Time
	App  string
	Body []byte
}

type UsageInput struct {
	Tenant   string
	Now      time.Time
	Records  *records.Store
	AIUsage  []platform.AIUsage
	Packages map[string]*protocol.InstalledPackage
	Position int64
	Entries  func(after int64) ([]JournalSlice, error)
}

type writeOrigin struct {
	Key    string
	App    string
	Record bool
}

type rowDiff struct {
	Key       [2]string
	HadPrev   bool
	PrevBytes int64
	HasNext   bool
	NextBytes int64
	Customer  bool
	Storage   bool
}

type writeEvent struct {
	Seq      int64
	Day      string
	Counted  bool
	Origin   writeOrigin
	RowDiffs []rowDiff
}

type UsageProjector struct {
	mu               sync.Mutex
	seq              int64
	byDay            map[string]int64
	byDayOrigin      map[string]map[string]int64
	origins          map[string]writeOrigin
	tail             []writeEvent
	rowsSynced       bool
	rowActive        map[[2]string]int64
	activeRecords    int64
	baseStorageBytes int64
	quotaValid       bool
	quotaPos         int64
	quotaLiveVer     uint64
	hasQuota         bool
	quota            protocol.TenantQuota
	softPrompts      map[string]bool
	mediaValid       bool
	mediaLiveSum     uint64
	mediaBlobBytes   int64
	aiLen            int
	aiTokens         int64
	aiCost           float64
}

const usageTailLimit = 512

func (p *UsageProjector) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seq = 0
	p.byDay = nil
	p.byDayOrigin = nil
	p.origins = nil
	p.tail = nil
	p.rowsSynced = false
	p.rowActive = nil
	p.activeRecords = 0
	p.baseStorageBytes = 0
	p.quotaValid = false
	p.hasQuota = false
	p.softPrompts = nil
	p.mediaValid = false
	p.aiLen = 0
	p.aiTokens = 0
	p.aiCost = 0
}

func (p *UsageProjector) invalidateQuota() {
	p.mu.Lock()
	p.quotaValid = false
	p.mu.Unlock()
}

func (p *UsageProjector) knownNoQuota() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.quotaValid && !p.hasQuota
}

func (p *UsageProjector) canCheckSoftFast() (*protocol.TenantQuota, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.quotaValid || !p.rowsSynced || !p.mediaValid {
		return nil, false
	}
	if !p.hasQuota {
		return nil, true
	}
	q := p.quota
	return &q, true
}

func (p *UsageProjector) cachedQuota(pos int64, store *records.Store) *protocol.TenantQuota {
	liveVer := store.LiveVersion(QuotaType)
	p.mu.Lock()
	if p.quotaValid && p.quotaLiveVer == liveVer {
		if !p.hasQuota {
			p.mu.Unlock()
			return nil
		}
		q := p.quota
		p.mu.Unlock()
		return &q
	}
	p.mu.Unlock()
	q := CurrentQuota(store)
	p.mu.Lock()
	p.quotaValid = true
	p.quotaPos = pos
	p.quotaLiveVer = liveVer
	if q == nil {
		p.hasQuota = false
		p.quota = protocol.TenantQuota{}
	} else {
		p.hasQuota = true
		p.quota = *q
	}
	p.mu.Unlock()
	return q
}

func (p *UsageProjector) isSoftPromptKnown(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.softPrompts[id]
}

func (p *UsageProjector) rememberSoftPrompt(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.softPrompts == nil {
		p.softPrompts = map[string]bool{}
	}
	p.softPrompts[id] = true
}

func (p *UsageProjector) advanceLocked(position int64, entries func(after int64) ([]JournalSlice, error)) {
	if position < p.seq && len(p.tail) == 0 {
		p.seq = 0
		p.byDay = nil
		p.byDayOrigin = nil
		p.origins = nil
		p.rowsSynced = false
		p.rowActive = nil
		p.activeRecords = 0
		p.baseStorageBytes = 0
	}
	if p.byDay == nil {
		p.byDay = map[string]int64{}
		p.byDayOrigin = map[string]map[string]int64{}
		p.origins = map[string]writeOrigin{}
	}
	if entries == nil || position <= p.seq {
		return
	}
	list, err := entries(p.seq)
	if err != nil {
		return
	}
	limit := int(position - p.seq)
	if limit > len(list) {
		limit = len(list)
	}
	for i := 0; i < limit; i++ {
		seq := p.seq + int64(i) + 1
		item := list[i]
		origin, counted, rows, exactRows, quotaTouched := inspectAcceptedEntry(item.App, item.Body)
		if quotaTouched {
			p.quotaValid = false
		}
		day := item.At.UTC().Format(time.DateOnly)
		ev := writeEvent{Seq: seq, Day: day, Counted: counted, Origin: origin}
		if counted {
			p.byDay[day]++
			if p.byDayOrigin[day] == nil {
				p.byDayOrigin[day] = map[string]int64{}
			}
			p.byDayOrigin[day][origin.Key]++
			p.origins[origin.Key] = origin
		}
		if p.rowsSynced {
			if !exactRows {
				p.rowsSynced = false
				p.rowActive = nil
			} else if len(rows) > 0 {
				ev.RowDiffs = make([]rowDiff, 0, len(rows))
				for _, r := range rows {
					if isMediaBlobType(r.Type) {
						p.mediaValid = false
					}
					if diff, ok := p.applyRowImageLocked(r.Type, r.ID, r.Value); ok {
						ev.RowDiffs = append(ev.RowDiffs, diff)
					}
				}
			}
		}
		if counted || len(ev.RowDiffs) > 0 {
			p.tail = append(p.tail, ev)
			if len(p.tail) > usageTailLimit {
				p.tail = p.tail[len(p.tail)-usageTailLimit:]
			}
		}
	}
	p.seq += int64(limit)
}

func (p *UsageProjector) applyRowImageLocked(typ, id string, val json.RawMessage) (rowDiff, bool) {
	if typ == "" || id == "" || isSystemBookkeepingType(typ) {
		return rowDiff{}, false
	}
	customer := isCustomerRecordType(typ)
	storage := countsAsStorageType(typ)
	if !customer && !storage {
		return rowDiff{}, false
	}
	var hdr struct {
		Archived bool `json:"archived"`
	}
	_ = json.Unmarshal(val, &hdr)
	key := [2]string{typ, id}
	prevBytes, hadPrev := p.rowActive[key]
	hasNext := !hdr.Archived
	nextBytes := int64(len(val))
	if hadPrev == hasNext && (!hasNext || prevBytes == nextBytes) {
		return rowDiff{}, false
	}
	if hadPrev {
		if customer {
			p.activeRecords--
		}
		if storage {
			p.baseStorageBytes -= prevBytes
		}
		delete(p.rowActive, key)
	}
	if hasNext {
		p.rowActive[key] = nextBytes
		if customer {
			p.activeRecords++
		}
		if storage {
			p.baseStorageBytes += nextBytes
		}
	}
	return rowDiff{Key: key, HadPrev: hadPrev, PrevBytes: prevBytes, HasNext: hasNext, NextBytes: nextBytes, Customer: customer, Storage: storage}, true
}

func (p *UsageProjector) rebuildRowsLocked(store *records.Store) {
	p.rowActive = map[[2]string]int64{}
	p.activeRecords = 0
	p.baseStorageBytes = 0
	if store == nil {
		p.rowsSynced = true
		return
	}
	for _, et := range store.SortedTypes() {
		info := et.Info()
		if info.ReadOnlyProjection() || isSystemBookkeepingType(info.Type) {
			continue
		}
		customer := isCustomerRecordType(info.Type)
		storage := countsAsStorageType(info.Type)
		if !customer && !storage {
			continue
		}
		for _, row := range et.Rows().All() {
			if row == nil || !row.Value.IsValid() {
				continue
			}
			val := row.Value
			if val.Kind() == reflect.Pointer {
				if val.IsNil() {
					continue
				}
				val = val.Elem()
			}
			hdr := records.Header(val)
			if hdr.Archived {
				continue
			}
			var imgBytes int64
			if raw, err := row.Image(); err == nil {
				imgBytes = int64(len(raw))
			}
			p.rowActive[[2]string{info.Type, hdr.ID}] = imgBytes
			if customer {
				p.activeRecords++
			}
			if storage {
				p.baseStorageBytes += imgBytes
			}
		}
	}
	p.rowsSynced = true
}

func (p *UsageProjector) snapshot(position int64, entries func(after int64) ([]JournalSlice, error)) (map[string]int64, map[string]map[string]int64, map[string]writeOrigin) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.advanceLocked(position, entries)
	byDay := maps.Clone(p.byDay)
	byOrigin := make(map[string]map[string]int64, len(p.byDayOrigin))
	for day, bucket := range p.byDayOrigin {
		byOrigin[day] = maps.Clone(bucket)
	}
	origins := maps.Clone(p.origins)
	if position > 0 && position < p.seq {
		for i := len(p.tail) - 1; i >= 0 && p.tail[i].Seq > position; i-- {
			ev := p.tail[i]
			if !ev.Counted {
				continue
			}
			byDay[ev.Day]--
			if byDay[ev.Day] <= 0 {
				delete(byDay, ev.Day)
			}
			if bucket := byOrigin[ev.Day]; bucket != nil {
				bucket[ev.Origin.Key]--
				if bucket[ev.Origin.Key] <= 0 {
					delete(bucket, ev.Origin.Key)
				}
			}
		}
	}
	return byDay, byOrigin, origins
}

type extractedRow struct {
	Type  string
	ID    string
	Value json.RawMessage
}

func inspectAcceptedEntry(entryApp string, raw []byte) (origin writeOrigin, counted bool, rows []extractedRow, exactRows bool, quotaTouched bool) {
	if len(raw) == 0 {
		return writeOrigin{}, false, nil, true, false
	}
	var envelope struct {
		Kind string `json:"kind"`
		App  string `json:"app"`
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return writeOrigin{}, false, nil, true, false
	}
	app := cmp.Or(envelope.App, entryApp, "platform")
	switch envelope.Kind {
	case "refusal", "usage-result", "work-result", "effect-result", "operation-claim", "host-result":
		return writeOrigin{}, false, nil, true, false
	case "record-batch":
		res, receipt, err := acceptedformat.DecodeBatch(raw)
		if err != nil {
			return writeOrigin{}, false, nil, false, false
		}
		app = cmp.Or(res.App, app)
		exact := len(res.DirectRows) == 0 && len(res.Definitions) == 0
		if len(res.Rows) > 0 {
			rows = make([]extractedRow, 0, len(res.Rows))
			for _, r := range res.Rows {
				if r.Image.Type == QuotaType {
					quotaTouched = true
				}
				if r.Image.Projection != nil {
					exact = false
				}
				rows = append(rows, extractedRow{Type: r.Image.Type, ID: r.Image.ID, Value: r.Image.Value})
			}
		}
		if sub, err := acceptedformat.BatchSubmission(res, receipt); err == nil {
			if typ := sub.GetTarget().GetType(); typ != "" {
				if typ == QuotaType {
					quotaTouched = true
				}
				if isSystemBookkeepingType(typ) {
					return writeOrigin{}, false, rows, exact, quotaTouched
				}
				return writeOrigin{Key: typ, App: app, Record: true}, true, rows, exact, quotaTouched
			}
		}
		if len(res.Rows) > 0 && res.Rows[0].Image.Type != "" {
			if isSystemBookkeepingType(res.Rows[0].Image.Type) {
				return writeOrigin{}, false, rows, exact, quotaTouched
			}
			return writeOrigin{Key: res.Rows[0].Image.Type, App: app, Record: true}, true, rows, exact, quotaTouched
		}
		return writeOrigin{Key: "app:" + app, App: app}, true, rows, exact, quotaTouched
	case "input-result":
		res, err := acceptedformat.DecodeInput(raw)
		if err != nil || res.Refusal != nil {
			return writeOrigin{}, false, nil, true, false
		}
		app = cmp.Or(res.App, app)
		if len(res.Rows) > 0 {
			rows = make([]extractedRow, 0, len(res.Rows))
			for _, r := range res.Rows {
				if r.Image.Type == QuotaType {
					quotaTouched = true
				}
				rows = append(rows, extractedRow{Type: r.Image.Type, ID: r.Image.ID, Value: r.Image.Value})
			}
		}
		return writeOrigin{Key: "app:" + app, App: app}, true, rows, true, quotaTouched
	case "release-result", "composite-result", "agent-result":
		return writeOrigin{Key: "app:" + app, App: app}, true, nil, false, false
	default:
		res, _, err := acceptedformat.DecodeRecord(raw)
		if err != nil {
			return writeOrigin{}, false, nil, false, false
		}
		app = cmp.Or(res.App, app)
		if res.Row.Type == QuotaType {
			quotaTouched = true
		}
		if res.Row.Type != "" {
			rows = []extractedRow{{Type: res.Row.Type, ID: res.Row.ID, Value: res.Row.Value}}
			if isSystemBookkeepingType(res.Row.Type) {
				return writeOrigin{}, false, rows, true, quotaTouched
			}
			return writeOrigin{Key: res.Row.Type, App: app, Record: true}, true, rows, true, quotaTouched
		}
		return writeOrigin{Key: "app:" + app, App: app}, true, nil, true, quotaTouched
	}
}

func classifyAcceptedWrite(entryApp string, raw []byte) (writeOrigin, bool) {
	origin, counted, _, _, _ := inspectAcceptedEntry(entryApp, raw)
	return origin, counted
}

type StagedQuotaDelta struct {
	Records      int64
	StorageBytes int64
	WritesToday  int64
}

func (d *StagedQuotaDelta) ObserveEntry(app string, raw []byte, entryAt, now time.Time, prior *records.Store) {
	_, counted, rows, _, _ := inspectAcceptedEntry(app, raw)
	if counted && entryAt.UTC().Format(time.DateOnly) == now.UTC().Format(time.DateOnly) {
		d.WritesToday++
	}
	for _, r := range rows {
		if r.Type == "" || r.ID == "" || isSystemBookkeepingType(r.Type) {
			continue
		}
		customer := isCustomerRecordType(r.Type)
		storage := countsAsStorageType(r.Type)
		if !customer && !storage {
			continue
		}
		var hdr struct {
			Archived bool `json:"archived"`
		}
		_ = json.Unmarshal(r.Value, &hdr)
		var hadPrev bool
		var prevBytes int64
		if prior != nil {
			if et := prior.Type(r.Type); et != nil {
				if row := et.Rows().Get(r.ID); row != nil && row.Value.IsValid() {
					val := row.Value
					if val.Kind() == reflect.Pointer && !val.IsNil() {
						val = val.Elem()
					}
					if val.Kind() != reflect.Pointer && !records.Header(val).Archived {
						hadPrev = true
						if img, err := row.Image(); err == nil {
							prevBytes = int64(len(img))
						}
					}
				}
			}
		}
		if hadPrev {
			if customer {
				d.Records--
			}
			if storage {
				d.StorageBytes -= prevBytes
			}
		}
		if !hdr.Archived {
			if customer {
				d.Records++
			}
			if storage {
				d.StorageBytes += int64(len(r.Value))
			}
		}
	}
}

func ProjectQuotaUsageFast(m *Monitoring, in UsageInput) (protocol.TenantUsage, bool) {
	if m == nil || m.projector == nil {
		return protocol.TenantUsage{}, false
	}
	now := in.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	today := now.Format(time.DateOnly)
	p := m.projector
	p.mu.Lock()
	p.advanceLocked(in.Position, in.Entries)
	canRollback := in.Position >= p.seq || (in.Position > 0 && len(p.tail) > 0 && in.Position >= p.tail[0].Seq-1)
	if !p.quotaValid || !p.rowsSynced || !p.mediaValid || !canRollback {
		p.mu.Unlock()
		return protocol.TenantUsage{}, false
	}
	recCount := p.activeRecords
	storeBytes := p.baseStorageBytes + p.mediaBlobBytes
	writesToday := p.byDay[today]
	if in.Position > 0 && in.Position < p.seq {
		for i := len(p.tail) - 1; i >= 0 && p.tail[i].Seq > in.Position; i-- {
			ev := p.tail[i]
			if ev.Counted && ev.Day == today && writesToday > 0 {
				writesToday--
			}
			for j := len(ev.RowDiffs) - 1; j >= 0; j-- {
				d := ev.RowDiffs[j]
				if d.HasNext {
					if d.Customer {
						recCount--
					}
					if d.Storage {
						storeBytes -= d.NextBytes
					}
				}
				if d.HadPrev {
					if d.Customer {
						recCount++
					}
					if d.Storage {
						storeBytes += d.PrevBytes
					}
				}
			}
		}
	}
	if len(in.AIUsage) < p.aiLen {
		p.aiLen = 0
		p.aiTokens = 0
		p.aiCost = 0
	}
	for i := p.aiLen; i < len(in.AIUsage); i++ {
		u := in.AIUsage[i]
		p.aiTokens += int64(u.Input + u.Output)
		p.aiCost += u.Cost
	}
	p.aiLen = len(in.AIUsage)
	aiTokens := p.aiTokens
	aiCost := roundMoney6(p.aiCost)
	p.mu.Unlock()

	var installedCount int64
	for _, pkg := range in.Packages {
		if pkg != nil && pkg.State == "active" {
			installedCount++
		}
	}
	return protocol.TenantUsage{
		Tenant:            in.Tenant,
		At:                now,
		Records:           recCount,
		StorageBytes:      storeBytes,
		WritesToday:       writesToday,
		AITokens:          aiTokens,
		AICost:            aiCost,
		InstalledPackages: installedCount,
	}, true
}

func ProjectQuotaUsage(m *Monitoring, in UsageInput, delta StagedQuotaDelta) protocol.TenantUsage {
	now := in.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	today := now.Format(time.DateOnly)

	projector := &UsageProjector{}
	if m != nil && m.projector != nil {
		projector = m.projector
	}

	var mediaSum uint64
	if in.Records != nil {
		mediaSum = in.Records.LiveVersion(platform.FileType) + in.Records.LiveVersion(platform.MediaSetType) + in.Records.LiveVersion(platform.MediaSetVersionType)
	}

	hasDelta := delta.Records != 0 || delta.StorageBytes != 0 || delta.WritesToday != 0

	projector.mu.Lock()
	projector.advanceLocked(in.Position, in.Entries)
	canRollback := in.Position >= projector.seq || (in.Position > 0 && len(projector.tail) > 0 && in.Position >= projector.tail[0].Seq-1)
	if !projector.rowsSynced || !canRollback {
		if !hasDelta {
			projector.rebuildRowsLocked(in.Records)
			if in.Position < projector.seq {
				projector.rowsSynced = false
			}
		}
	}
	recCount := projector.activeRecords + delta.Records
	storeBytes := projector.baseStorageBytes + delta.StorageBytes
	writesToday := projector.byDay[today] + delta.WritesToday

	if canRollback && in.Position > 0 && in.Position < projector.seq {
		for i := len(projector.tail) - 1; i >= 0 && projector.tail[i].Seq > in.Position; i-- {
			ev := projector.tail[i]
			if ev.Counted && ev.Day == today && writesToday > 0 {
				writesToday--
			}
			for j := len(ev.RowDiffs) - 1; j >= 0; j-- {
				d := ev.RowDiffs[j]
				if d.HasNext {
					if d.Customer {
						recCount--
					}
					if d.Storage {
						storeBytes -= d.NextBytes
					}
				}
				if d.HadPrev {
					if d.Customer {
						recCount++
					}
					if d.Storage {
						storeBytes += d.PrevBytes
					}
				}
			}
		}
	}

	needMediaScan := (!projector.mediaValid || projector.mediaLiveSum != mediaSum) && mediaSum > 0
	mediaBytes := projector.mediaBlobBytes
	if mediaSum == 0 && !projector.mediaValid {
		projector.mediaValid = true
		projector.mediaLiveSum = 0
		projector.mediaBlobBytes = 0
		mediaBytes = 0
	}

	if len(in.AIUsage) < projector.aiLen {
		projector.aiLen = 0
		projector.aiTokens = 0
		projector.aiCost = 0
	}
	for i := projector.aiLen; i < len(in.AIUsage); i++ {
		u := in.AIUsage[i]
		projector.aiTokens += int64(u.Input + u.Output)
		projector.aiCost += u.Cost
	}
	projector.aiLen = len(in.AIUsage)
	aiTokens := projector.aiTokens
	aiCost := roundMoney6(projector.aiCost)
	projector.mu.Unlock()

	if needMediaScan && in.Records != nil {
		mediaBytes = computeMediaBlobBytes(in.Records)
		projector.mu.Lock()
		projector.mediaValid = true
		projector.mediaLiveSum = mediaSum
		projector.mediaBlobBytes = mediaBytes
		projector.mu.Unlock()
	}

	var installedCount int64
	for _, pkg := range in.Packages {
		if pkg != nil && pkg.State == "active" {
			installedCount++
		}
	}

	return protocol.TenantUsage{
		Tenant:            in.Tenant,
		At:                now,
		Records:           recCount,
		StorageBytes:      storeBytes + mediaBytes,
		WritesToday:       writesToday,
		AITokens:          aiTokens,
		AICost:            aiCost,
		InstalledPackages: installedCount,
	}
}

func computeMediaBlobBytes(store *records.Store) int64 {
	seenHashes := map[string]bool{}
	var total int64
	for _, typ := range []string{platform.FileType, platform.MediaSetType, platform.MediaSetVersionType} {
		et := store.Type(typ)
		if et == nil {
			continue
		}
		for _, row := range et.Rows().All() {
			if row == nil || !row.Value.IsValid() {
				continue
			}
			val := row.Value
			if val.Kind() == reflect.Pointer {
				if val.IsNil() {
					continue
				}
				val = val.Elem()
			}
			if records.Header(val).Archived {
				continue
			}
			switch typed := val.Interface().(type) {
			case platform.File:
				if typed.Size > 0 && (typed.Hash == "" || !seenHashes[typed.Hash]) {
					if typed.Hash != "" {
						seenHashes[typed.Hash] = true
					}
					total += int64(typed.Size)
				}
			case platform.MediaSet:
				for _, item := range typed.Items {
					if item.Size > 0 && (item.Hash == "" || !seenHashes[item.Hash]) {
						if item.Hash != "" {
							seenHashes[item.Hash] = true
						}
						total += int64(item.Size)
					}
				}
			case platform.MediaSetVersion:
				for _, item := range typed.Items {
					if item.Size > 0 && (item.Hash == "" || !seenHashes[item.Hash]) {
						if item.Hash != "" {
							seenHashes[item.Hash] = true
						}
						total += int64(item.Size)
					}
				}
			}
		}
	}
	return total
}
