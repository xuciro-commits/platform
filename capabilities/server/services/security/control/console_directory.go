package control

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"iter"
	"maps"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
	"slices"
	"strings"
	"sync"
)

const (
	directoryShards = 64
	jsonChunkTarget = 64
	jsonChunkMax    = 96
)

func directoryShard(key string) uint {
	var h uint64 = 14695981039346656037
	for i := 0; i < len(key); i++ {
		h ^= uint64(key[i])
		h *= 1099511628211
	}
	return uint(h & (directoryShards - 1))
}

type shardedMap[V any] struct {
	shards [directoryShards]map[string]V
	shared uint64
	count  int
}

func (m *shardedMap[V]) Fork() shardedMap[V] {
	m.shared = ^uint64(0)
	cp := *m
	cp.shared = ^uint64(0)
	return cp
}

func (m *shardedMap[V]) Len() int { return m.count }

func (m *shardedMap[V]) Get(key string) V {
	s := m.shards[directoryShard(key)]
	if s == nil {
		var zero V
		return zero
	}
	return s[key]
}

func (m *shardedMap[V]) Has(key string) (V, bool) {
	s := m.shards[directoryShard(key)]
	if s == nil {
		var zero V
		return zero, false
	}
	v, ok := s[key]
	return v, ok
}

func (m *shardedMap[V]) detachShard(idx uint) map[string]V {
	bit := uint64(1) << idx
	cur := m.shards[idx]
	if (m.shared & bit) != 0 {
		if cur == nil {
			cur = map[string]V{}
		} else {
			cur = maps.Clone(cur)
		}
		m.shards[idx] = cur
		m.shared &^= bit
	} else if cur == nil {
		cur = map[string]V{}
		m.shards[idx] = cur
	}
	return cur
}

func (m *shardedMap[V]) Set(key string, val V) {
	idx := directoryShard(key)
	s := m.detachShard(idx)
	if _, existed := s[key]; !existed {
		m.count++
	}
	s[key] = val
}

func (m *shardedMap[V]) Delete(key string) bool {
	idx := directoryShard(key)
	cur := m.shards[idx]
	if cur == nil {
		return false
	}
	if _, existed := cur[key]; !existed {
		return false
	}
	s := m.detachShard(idx)
	delete(s, key)
	m.count--
	return true
}

func (m *shardedMap[V]) DeleteFunc(fn func(string, V) bool) []string {
	var removed []string
	for idx := uint(0); idx < directoryShards; idx++ {
		cur := m.shards[idx]
		if len(cur) == 0 {
			continue
		}
		var hits []string
		for k, v := range cur {
			if fn(k, v) {
				hits = append(hits, k)
			}
		}
		if len(hits) == 0 {
			continue
		}
		s := m.detachShard(idx)
		for _, k := range hits {
			delete(s, k)
			m.count--
		}
		removed = append(removed, hits...)
	}
	return removed
}

func (m *shardedMap[V]) All() iter.Seq2[string, V] {
	return func(yield func(string, V) bool) {
		for idx := 0; idx < directoryShards; idx++ {
			for k, v := range m.shards[idx] {
				if !yield(k, v) {
					return
				}
			}
		}
	}
}

func (m *shardedMap[V]) Keys() []string {
	out := make([]string, 0, m.count)
	for idx := 0; idx < directoryShards; idx++ {
		for k := range m.shards[idx] {
			out = append(out, k)
		}
	}
	return out
}

func (m *shardedMap[V]) ToMap(cloneVal func(V) V) map[string]V {
	out := make(map[string]V, m.count)
	for idx := 0; idx < directoryShards; idx++ {
		for k, v := range m.shards[idx] {
			if cloneVal != nil {
				v = cloneVal(v)
			}
			out[k] = v
		}
	}
	return out
}

func newShardedFromMap[V any](src map[string]V, cloneVal func(V) V) shardedMap[V] {
	var out shardedMap[V]
	for k, v := range src {
		if cloneVal != nil {
			v = cloneVal(v)
		}
		idx := directoryShard(k)
		if out.shards[idx] == nil {
			out.shards[idx] = map[string]V{}
		}
		out.shards[idx][k] = v
		out.count++
	}
	return out
}

type jsonKV struct {
	key string
	raw []byte
}

type jsonChunk struct {
	entries []jsonKV
	joined  []byte
}

func rebuildChunkJoined(entries []jsonKV) []byte {
	if len(entries) == 0 {
		return nil
	}
	total := len(entries) - 1
	for _, e := range entries {
		total += len(e.raw)
	}
	buf := make([]byte, 0, total)
	for i, e := range entries {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, e.raw...)
	}
	return buf
}

type cowJSONChunks struct {
	chunks   []*jsonChunk
	byteSize int
}

func buildCOWJSONChunks(items []jsonKV) cowJSONChunks {
	if len(items) == 0 {
		return cowJSONChunks{}
	}
	slices.SortFunc(items, func(a, b jsonKV) int { return strings.Compare(a.key, b.key) })
	var out cowJSONChunks
	for start := 0; start < len(items); start += jsonChunkTarget {
		end := min(start+jsonChunkTarget, len(items))
		part := slices.Clone(items[start:end])
		joined := rebuildChunkJoined(part)
		out.chunks = append(out.chunks, &jsonChunk{entries: part, joined: joined})
		out.byteSize += len(joined)
	}
	return out
}

func (c *cowJSONChunks) ApplyDirty(dirty map[string]struct{}, encode func(string) ([]byte, bool)) {
	if len(dirty) == 0 {
		return
	}
	keys := make([]string, 0, len(dirty))
	for k := range dirty {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if len(c.chunks) == 0 {
		var items []jsonKV
		for _, k := range keys {
			if raw, ok := encode(k); ok {
				items = append(items, jsonKV{key: k, raw: raw})
			}
		}
		*c = buildCOWJSONChunks(items)
		return
	}
	chunks := slices.Clone(c.chunks)
	cloned := map[int]bool{}
	touch := func(idx int) *jsonChunk {
		if !cloned[idx] {
			cp := &jsonChunk{entries: slices.Clone(chunks[idx].entries)}
			chunks[idx] = cp
			cloned[idx] = true
		}
		return chunks[idx]
	}
	for _, k := range keys {
		raw, exists := encode(k)
		ci := len(chunks) - 1
		for i := 0; i < len(chunks); i++ {
			lastKey := chunks[i].entries[len(chunks[i].entries)-1].key
			if k <= lastKey {
				ci = i
				break
			}
		}
		ch := touch(ci)
		pos, found := slices.BinarySearchFunc(ch.entries, k, func(e jsonKV, target string) int {
			return strings.Compare(e.key, target)
		})
		if exists {
			if found {
				ch.entries[pos].raw = raw
			} else {
				ch.entries = slices.Insert(ch.entries, pos, jsonKV{key: k, raw: raw})
			}
		} else if found {
			ch.entries = slices.Delete(ch.entries, pos, pos+1)
		}
	}
	var rebuilt []*jsonChunk
	totalBytes := 0
	for i, ch := range chunks {
		if len(ch.entries) == 0 {
			continue
		}
		if !cloned[i] {
			rebuilt = append(rebuilt, ch)
			totalBytes += len(ch.joined)
			continue
		}
		if len(ch.entries) <= jsonChunkMax {
			ch.joined = rebuildChunkJoined(ch.entries)
			rebuilt = append(rebuilt, ch)
			totalBytes += len(ch.joined)
			continue
		}
		mid := len(ch.entries) / 2
		left := slices.Clone(ch.entries[:mid])
		right := slices.Clone(ch.entries[mid:])
		lc := &jsonChunk{entries: left, joined: rebuildChunkJoined(left)}
		rc := &jsonChunk{entries: right, joined: rebuildChunkJoined(right)}
		rebuilt = append(rebuilt, lc, rc)
		totalBytes += len(lc.joined) + len(rc.joined)
	}
	c.chunks = rebuilt
	c.byteSize = totalBytes
}

func (c cowJSONChunks) AppendObject(dst []byte) []byte {
	dst = append(dst, '{')
	for i, ch := range c.chunks {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = append(dst, ch.joined...)
	}
	return append(dst, '}')
}

func (c cowJSONChunks) WriteObject(w io.Writer) {
	_, _ = w.Write([]byte{'{'})
	for i, ch := range c.chunks {
		if i > 0 {
			_, _ = w.Write([]byte{','})
		}
		_, _ = w.Write(ch.joined)
	}
	_, _ = w.Write([]byte{'}'})
}

func encodeCanonicalKV(key string, val any) ([]byte, error) {
	kRaw, err := json.Marshal(key)
	if err != nil {
		return nil, err
	}
	vRaw, err := json.Marshal(val)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, 0, len(kRaw)+1+len(vRaw)+8)
	buf, err = runtimeprotocol.AppendCanonicalJSON(buf, kRaw)
	if err != nil {
		return nil, err
	}
	buf = append(buf, ':')
	buf, err = runtimeprotocol.AppendCanonicalJSON(buf, vRaw)
	if err != nil {
		return nil, err
	}
	return buf, nil
}

func encodeCanonicalStringKV(key, val string) ([]byte, error) {
	kRaw, err := json.Marshal(key)
	if err != nil {
		return nil, err
	}
	vRaw, err := json.Marshal(val)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, 0, len(kRaw)+1+len(vRaw)+4)
	buf, err = runtimeprotocol.AppendCanonicalJSON(buf, kRaw)
	if err != nil {
		return nil, err
	}
	buf = append(buf, ':')
	buf, err = runtimeprotocol.AppendCanonicalJSON(buf, vRaw)
	if err != nil {
		return nil, err
	}
	return buf, nil
}

func cloneMemberPtr(m *platform.Member) *platform.Member {
	if m == nil {
		return nil
	}
	cp := clone(m)
	return &cp
}

func cloneProfilePtr(p *runtimeprotocol.Profile) *runtimeprotocol.Profile {
	if p == nil {
		return nil
	}
	cp := *p
	if p.InApp != nil {
		v := *p.InApp
		cp.InApp = &v
	}
	if p.Mail != nil {
		v := *p.Mail
		cp.Mail = &v
	}
	return &cp
}

func cloneTokensMap(src map[string]*Token) map[string]*Token {
	if src == nil {
		return map[string]*Token{}
	}
	out := make(map[string]*Token, len(src))
	for k, t := range src {
		if t == nil {
			continue
		}
		cp := *t
		cp.Scopes = slices.Clone(t.Scopes)
		out[k] = &cp
	}
	return out
}

func cloneInviteLinksMap(src map[string]*InviteLink) map[string]*InviteLink {
	if src == nil {
		return map[string]*InviteLink{}
	}
	out := make(map[string]*InviteLink, len(src))
	for k, l := range src {
		if l == nil {
			continue
		}
		cp := *l
		cp.Grants = slices.Clone(l.Grants)
		out[k] = &cp
	}
	return out
}

func cloneAccessRequestsMap(src map[string]*AccessRequest) map[string]*AccessRequest {
	if src == nil {
		return map[string]*AccessRequest{}
	}
	out := make(map[string]*AccessRequest, len(src))
	for k, r := range src {
		if r == nil {
			continue
		}
		cp := *r
		cp.Approvers = slices.Clone(r.Approvers)
		out[k] = &cp
	}
	return out
}

func cloneAuthzState(s platform.AuthorizationState) platform.AuthorizationState {
	var out platform.AuthorizationState
	if s.Markings != nil {
		out.Markings = make(map[string]*platform.Marking, len(s.Markings))
		for k, v := range s.Markings {
			if v != nil {
				cp := *v
				cp.Members = slices.Clone(v.Members)
				cp.Teams = slices.Clone(v.Teams)
				cp.Declassifiers = slices.Clone(v.Declassifiers)
				cp.DeclassifierTeams = slices.Clone(v.DeclassifierTeams)
				out.Markings[k] = &cp
			}
		}
	}
	if s.Projects != nil {
		out.Projects = make(map[string]*platform.BuildProject, len(s.Projects))
		for k, v := range s.Projects {
			if v != nil {
				cp := *v
				cp.Members = slices.Clone(v.Members)
				out.Projects[k] = &cp
			}
		}
	}
	if s.Roles != nil {
		out.Roles = make(map[string]*platform.CustomRole, len(s.Roles))
		for k, v := range s.Roles {
			if v != nil {
				cp := *v
				cp.Actions = slices.Clone(v.Actions)
				out.Roles[k] = &cp
			}
		}
	}
	if s.Policies != nil {
		out.Policies = make(map[string]*platform.PolicyRecord, len(s.Policies))
		for k, v := range s.Policies {
			if v != nil {
				cp := *v
				cp.Where = maps.Clone(v.Where)
				out.Policies[k] = &cp
			}
		}
	}
	if s.Teams != nil {
		out.Teams = make(map[string]*platform.Team, len(s.Teams))
		for k, v := range s.Teams {
			if v != nil {
				cp := *v
				cp.Members = slices.Clone(v.Members)
				cp.Grants = slices.Clone(v.Grants)
				out.Teams[k] = &cp
			}
		}
	}
	return out
}

func clonePkgState(s runtimeprotocol.PackageState) runtimeprotocol.PackageState {
	var out runtimeprotocol.PackageState
	if s.Packages != nil {
		out.Packages = make(map[string]*runtimeprotocol.InstalledPackage, len(s.Packages))
		for k, v := range s.Packages {
			if v != nil {
				cp := *v
				cp.Contributions = slices.Clone(v.Contributions)
				cp.DemoRecords = slices.Clone(v.DemoRecords)
				cp.Retained = slices.Clone(v.Retained)
				cp.Migration = v.Migration.Clone()
				out.Packages[k] = &cp
			}
		}
	}
	if s.Sources != nil {
		out.Sources = maps.Clone(s.Sources)
	}
	if s.Libraries != nil {
		out.Libraries = maps.Clone(s.Libraries)
	}
	if s.FlowClosures != nil {
		out.FlowClosures = runtimeprotocol.CloneFlowClosures(s.FlowClosures)
	}
	return out
}

type verifiedConsoleSnapshot struct {
	tenant       string
	digest       string
	members      shardedMap[*platform.Member]
	subjects     shardedMap[string]
	profiles     shardedMap[*runtimeprotocol.Profile]
	membersJSON  cowJSONChunks
	subjectsJSON cowJSONChunks
	profilesJSON cowJSONChunks
	tokens       map[string]*Token
	inviteLinks  map[string]*InviteLink
	accessReqs   map[string]*AccessRequest
	policies     platform.AuthorizationState
	packages     runtimeprotocol.PackageState
	credentials  map[string]runtimeprotocol.CredentialState
}

const verifiedConsoleRingSize = 32

var verifiedConsoleRing struct {
	mu    sync.RWMutex
	next  int
	slots [verifiedConsoleRingSize]verifiedConsoleSnapshot
}

func rememberVerifiedConsole(snap verifiedConsoleSnapshot) {
	if snap.tenant == "" || snap.digest == "" {
		return
	}
	verifiedConsoleRing.mu.Lock()
	for i := range verifiedConsoleRing.slots {
		if verifiedConsoleRing.slots[i].tenant == snap.tenant && verifiedConsoleRing.slots[i].digest == snap.digest {
			verifiedConsoleRing.mu.Unlock()
			return
		}
	}
	verifiedConsoleRing.slots[verifiedConsoleRing.next] = snap
	verifiedConsoleRing.next = (verifiedConsoleRing.next + 1) % verifiedConsoleRingSize
	verifiedConsoleRing.mu.Unlock()
}

func lookupVerifiedConsole(tenant, digest string) (verifiedConsoleSnapshot, bool) {
	if tenant == "" || digest == "" {
		return verifiedConsoleSnapshot{}, false
	}
	verifiedConsoleRing.mu.RLock()
	defer verifiedConsoleRing.mu.RUnlock()
	for i := range verifiedConsoleRing.slots {
		s := &verifiedConsoleRing.slots[i]
		if s.tenant == tenant && s.digest == digest {
			cp := *s
			cp.members.shared = ^uint64(0)
			cp.subjects.shared = ^uint64(0)
			cp.profiles.shared = ^uint64(0)
			return cp, true
		}
	}
	return verifiedConsoleSnapshot{}, false
}

func (d *Console) invalidateStateLocked() {
	if len(d.acceptedState) > 0 && d.acceptedDigest != "" {
		d.prevAcceptedState = d.acceptedState
		d.prevAcceptedDigest = d.acceptedDigest
	}
	d.acceptedState = nil
	d.acceptedDigest = ""
	d.acceptedValid = false
}

func (d *Console) setMember(id string, m *platform.Member) {
	d.invalidateStateLocked()
	d.members.Set(id, m)
	if d.dirtyMembers == nil {
		d.dirtyMembers = map[string]struct{}{}
	}
	d.dirtyMembers[id] = struct{}{}
	if d.deltaMembers == nil {
		d.deltaMembers = map[string]struct{}{}
	}
	d.deltaMembers[id] = struct{}{}
}

func (d *Console) setSubject(subject, id string) {
	d.invalidateStateLocked()
	d.subjects.Set(subject, id)
	if d.dirtySubjects == nil {
		d.dirtySubjects = map[string]struct{}{}
	}
	d.dirtySubjects[subject] = struct{}{}
	if d.deltaSubjects == nil {
		d.deltaSubjects = map[string]struct{}{}
	}
	d.deltaSubjects[subject] = struct{}{}
}

func (d *Console) deleteSubjectsForMember(memberID string) {
	removed := d.subjects.DeleteFunc(func(_, id string) bool { return id == memberID })
	if len(removed) == 0 {
		return
	}
	d.invalidateStateLocked()
	if d.dirtySubjects == nil {
		d.dirtySubjects = map[string]struct{}{}
	}
	if d.deltaSubjects == nil {
		d.deltaSubjects = map[string]struct{}{}
	}
	for _, s := range removed {
		d.dirtySubjects[s] = struct{}{}
		d.deltaSubjects[s] = struct{}{}
	}
}

func (d *Console) setProfile(id string, p *runtimeprotocol.Profile) {
	d.invalidateStateLocked()
	d.profiles.Set(id, p)
	if d.dirtyProfiles == nil {
		d.dirtyProfiles = map[string]struct{}{}
	}
	d.dirtyProfiles[id] = struct{}{}
	if d.deltaProfiles == nil {
		d.deltaProfiles = map[string]struct{}{}
	}
	d.deltaProfiles[id] = struct{}{}
}

func (d *Console) detachProfile(id string) *runtimeprotocol.Profile {
	p := d.profiles.Get(id)
	if p == nil {
		return nil
	}
	cp := cloneProfilePtr(p)
	d.setProfile(id, cp)
	return cp
}

func (d *Console) detachTokens() {
	d.nonDirectoryDirty = true
	d.invalidateStateLocked()
	if d.tokensShared {
		d.tokens = cloneTokensMap(d.tokens)
		d.tokensShared = false
	}
}

func (d *Console) detachInviteLinks() {
	d.nonDirectoryDirty = true
	d.invalidateStateLocked()
	if d.inviteLinksShared {
		d.inviteLinks = cloneInviteLinksMap(d.inviteLinks)
		d.inviteLinksShared = false
	}
}

func (d *Console) detachAccessRequests() {
	d.nonDirectoryDirty = true
	d.invalidateStateLocked()
	if d.accessRequestsShared {
		d.accessRequests = cloneAccessRequestsMap(d.accessRequests)
		d.accessRequestsShared = false
	}
}

func (d *Console) resetDirectoryLocked(members map[string]*platform.Member, subjects map[string]string, profiles map[string]*runtimeprotocol.Profile) error {
	d.members = newShardedFromMap(members, cloneMemberPtr)
	d.subjects = newShardedFromMap(subjects, nil)
	d.profiles = newShardedFromMap(profiles, cloneProfilePtr)
	d.dirtyMembers, d.dirtySubjects, d.dirtyProfiles = nil, nil, nil
	d.deltaMembers, d.deltaSubjects, d.deltaProfiles = nil, nil, nil
	d.deltaBaseDigest = ""
	d.nonDirectoryDirty = false

	mItems := make([]jsonKV, 0, d.members.Len())
	for k, v := range d.members.All() {
		raw, err := encodeCanonicalKV(k, v)
		if err != nil {
			return err
		}
		mItems = append(mItems, jsonKV{key: k, raw: raw})
	}
	d.membersJSON = buildCOWJSONChunks(mItems)

	sItems := make([]jsonKV, 0, d.subjects.Len())
	for k, v := range d.subjects.All() {
		raw, err := encodeCanonicalStringKV(k, v)
		if err != nil {
			return err
		}
		sItems = append(sItems, jsonKV{key: k, raw: raw})
	}
	d.subjectsJSON = buildCOWJSONChunks(sItems)

	pItems := make([]jsonKV, 0, d.profiles.Len())
	for k, v := range d.profiles.All() {
		raw, err := encodeCanonicalKV(k, v)
		if err != nil {
			return err
		}
		pItems = append(pItems, jsonKV{key: k, raw: raw})
	}
	d.profilesJSON = buildCOWJSONChunks(pItems)
	return nil
}

func (d *Console) syncJSONChunksLocked() error {
	var encodeErr error
	if len(d.dirtyMembers) > 0 {
		d.membersJSON.ApplyDirty(d.dirtyMembers, func(k string) ([]byte, bool) {
			m := d.members.Get(k)
			if m == nil {
				return nil, false
			}
			if k == "" || m.ID != k || m.Tenant != d.tenant || m.Roles == nil {
				if encodeErr == nil {
					encodeErr = errInvalidConsoleState("accepted directory has invalid member")
				}
				return nil, false
			}
			raw, err := encodeCanonicalKV(k, m)
			if err != nil && encodeErr == nil {
				encodeErr = err
			}
			return raw, err == nil
		})
		d.dirtyMembers = nil
	}
	if encodeErr != nil {
		return encodeErr
	}
	if len(d.dirtySubjects) > 0 {
		d.subjectsJSON.ApplyDirty(d.dirtySubjects, func(k string) ([]byte, bool) {
			id, ok := d.subjects.Has(k)
			if !ok {
				return nil, false
			}
			if k == "" || id == "" || d.members.Get(id) == nil {
				if encodeErr == nil {
					encodeErr = errInvalidConsoleState("accepted directory has invalid subject")
				}
				return nil, false
			}
			raw, err := encodeCanonicalStringKV(k, id)
			if err != nil && encodeErr == nil {
				encodeErr = err
			}
			return raw, err == nil
		})
		d.dirtySubjects = nil
	}
	if encodeErr != nil {
		return encodeErr
	}
	if len(d.dirtyProfiles) > 0 {
		d.profilesJSON.ApplyDirty(d.dirtyProfiles, func(k string) ([]byte, bool) {
			p := d.profiles.Get(k)
			if p == nil {
				return nil, false
			}
			raw, err := encodeCanonicalKV(k, p)
			if err != nil && encodeErr == nil {
				encodeErr = err
			}
			return raw, err == nil
		})
		d.dirtyProfiles = nil
	}
	return encodeErr
}

type consolePartBeforeMembers struct {
	AccessRequests map[string]*AccessRequest                  `json:"accessRequests,omitempty"`
	Credentials    map[string]runtimeprotocol.CredentialState `json:"credentials,omitempty"`
	FlowClosures   map[string][]string                        `json:"flowClosures,omitempty"`
	InviteLinks    map[string]*InviteLink                     `json:"inviteLinks,omitempty"`
	Markings       map[string]*platform.Marking               `json:"markings,omitempty"`
}

type consolePartBeforeProfiles struct {
	PackageLibraries map[string]runtimeprotocol.PackageLibrary    `json:"packageLibraries,omitempty"`
	PackageSources   map[string]runtimeprotocol.PackageSource     `json:"packageSources,omitempty"`
	Packages         map[string]*runtimeprotocol.InstalledPackage `json:"packages,omitempty"`
	Policies         map[string]*platform.PolicyRecord            `json:"policies,omitempty"`
}

type consolePartBeforeSubjects struct {
	Projects map[string]*platform.BuildProject `json:"projects,omitempty"`
	Roles    map[string]*platform.CustomRole   `json:"roles,omitempty"`
}

type consolePartAfterSubjects struct {
	Teams  map[string]*platform.Team `json:"teams,omitempty"`
	Tokens map[string]*Token         `json:"tokens,omitempty"`
}

func encodeCanonicalObjectInner(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if string(raw) == "{}" {
		return nil, nil
	}
	canon, err := runtimeprotocol.AppendCanonicalJSON(make([]byte, 0, len(raw)), raw)
	if err != nil {
		return nil, err
	}
	return canon[1 : len(canon)-1], nil
}

type consoleJSONParts struct {
	p1, p2, p3, p4 []byte
}

func buildConsoleParts(accessReqs map[string]*AccessRequest, credentials map[string]runtimeprotocol.CredentialState, inviteLinks map[string]*InviteLink, policies platform.AuthorizationState, packages runtimeprotocol.PackageState, tokens map[string]*Token) (consoleJSONParts, error) {
	var out consoleJSONParts
	var err error
	if out.p1, err = encodeCanonicalObjectInner(consolePartBeforeMembers{
		AccessRequests: accessReqs, Credentials: credentials, FlowClosures: packages.FlowClosures, InviteLinks: inviteLinks, Markings: policies.Markings,
	}); err != nil {
		return out, err
	}
	if out.p2, err = encodeCanonicalObjectInner(consolePartBeforeProfiles{
		PackageLibraries: packages.Libraries, PackageSources: packages.Sources, Packages: packages.Packages, Policies: policies.Policies,
	}); err != nil {
		return out, err
	}
	if out.p3, err = encodeCanonicalObjectInner(consolePartBeforeSubjects{
		Projects: policies.Projects, Roles: policies.Roles,
	}); err != nil {
		return out, err
	}
	if out.p4, err = encodeCanonicalObjectInner(consolePartAfterSubjects{
		Teams: policies.Teams, Tokens: tokens,
	}); err != nil {
		return out, err
	}
	return out, nil
}

func writeConsoleCanonical(w io.Writer, parts consoleJSONParts, membersJSON, profilesJSON, subjectsJSON cowJSONChunks, hasProfiles bool) {
	_, _ = w.Write([]byte{'{'})
	if len(parts.p1) > 0 {
		_, _ = w.Write(parts.p1)
		_, _ = w.Write([]byte{','})
	}
	_, _ = w.Write([]byte(`"members":`))
	membersJSON.WriteObject(w)
	if len(parts.p2) > 0 {
		_, _ = w.Write([]byte{','})
		_, _ = w.Write(parts.p2)
	}
	if hasProfiles {
		_, _ = w.Write([]byte(`,"profiles":`))
		profilesJSON.WriteObject(w)
	}
	if len(parts.p3) > 0 {
		_, _ = w.Write([]byte{','})
		_, _ = w.Write(parts.p3)
	}
	_, _ = w.Write([]byte(`,"subjects":`))
	subjectsJSON.WriteObject(w)
	if len(parts.p4) > 0 {
		_, _ = w.Write([]byte{','})
		_, _ = w.Write(parts.p4)
	}
	_, _ = w.Write([]byte{'}'})
}

func assembleConsoleBytes(parts consoleJSONParts, membersJSON, profilesJSON, subjectsJSON cowJSONChunks, hasProfiles bool) json.RawMessage {
	est := membersJSON.byteSize + subjectsJSON.byteSize + profilesJSON.byteSize + len(parts.p1) + len(parts.p2) + len(parts.p3) + len(parts.p4) + 64
	var buf bytes.Buffer
	buf.Grow(est)
	writeConsoleCanonical(&buf, parts, membersJSON, profilesJSON, subjectsJSON, hasProfiles)
	return buf.Bytes()
}

func (s *verifiedConsoleSnapshot) materializeBytes() (json.RawMessage, error) {
	parts, err := buildConsoleParts(s.accessReqs, s.credentials, s.inviteLinks, s.policies, s.packages, s.tokens)
	if err != nil {
		return nil, err
	}
	return assembleConsoleBytes(parts, s.membersJSON, s.profilesJSON, s.subjectsJSON, s.profiles.Len() > 0), nil
}

func (d *Console) buildAcceptedStateLocked() (json.RawMessage, string, error) {
	if err := d.syncJSONChunksLocked(); err != nil {
		return nil, "", err
	}
	policies := d.ConsolePolicies.SnapshotState()
	packages := d.ConsolePackages.SnapshotState()
	credentials := d.Credentials.SnapshotState()
	parts, err := buildConsoleParts(d.accessRequests, credentials, d.inviteLinks, policies, packages, d.tokens)
	if err != nil {
		return nil, "", err
	}
	buf := assembleConsoleBytes(parts, d.membersJSON, d.profilesJSON, d.subjectsJSON, d.profiles.Len() > 0)
	digest := sha256HexBytes(buf)
	d.rememberCurrentVerifiedLocked(digest, policies, packages, credentials)
	return buf, digest, nil
}

func (d *Console) computeAcceptedDigestLocked() (string, error) {
	if d.acceptedDigest != "" {
		return d.acceptedDigest, nil
	}
	if err := d.syncJSONChunksLocked(); err != nil {
		return "", err
	}
	policies := d.ConsolePolicies.SnapshotState()
	packages := d.ConsolePackages.SnapshotState()
	credentials := d.Credentials.SnapshotState()
	parts, err := buildConsoleParts(d.accessRequests, credentials, d.inviteLinks, policies, packages, d.tokens)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	writeConsoleCanonical(h, parts, d.membersJSON, d.profilesJSON, d.subjectsJSON, d.profiles.Len() > 0)
	var sum [sha256.Size]byte
	digest := hex.EncodeToString(h.Sum(sum[:0]))
	d.acceptedDigest = digest
	d.rememberCurrentVerifiedLocked(digest, policies, packages, credentials)
	return digest, nil
}

func (d *Console) rememberCurrentVerifiedLocked(digest string, policies platform.AuthorizationState, packages runtimeprotocol.PackageState, credentials map[string]runtimeprotocol.CredentialState) {
	if err := d.validateCurrentLocked(packages, d.inviteLinks, d.accessRequests); err == nil {
		d.acceptedValid = true
		d.tokensShared = true
		d.inviteLinksShared = true
		d.accessRequestsShared = true
		rememberVerifiedConsole(verifiedConsoleSnapshot{
			tenant:       d.tenant,
			digest:       digest,
			members:      d.members.Fork(),
			subjects:     d.subjects.Fork(),
			profiles:     d.profiles.Fork(),
			membersJSON:  d.membersJSON,
			subjectsJSON: d.subjectsJSON,
			profilesJSON: d.profilesJSON,
			tokens:       cloneTokensMap(d.tokens),
			inviteLinks:  cloneInviteLinksMap(d.inviteLinks),
			accessReqs:   cloneAccessRequestsMap(d.accessRequests),
			policies:     cloneAuthzState(policies),
			packages:     clonePkgState(packages),
			credentials:  maps.Clone(credentials),
		})
	}
}

func (d *Console) validateCurrentLocked(packages runtimeprotocol.PackageState, links map[string]*InviteLink, requests map[string]*AccessRequest) error {
	if err := runtimeprotocol.ValidateFlowClosures(packages.FlowClosures); err != nil {
		return err
	}
	for digest, source := range packages.Sources {
		if digest != source.Digest || !platform.ValidDigest(digest) || source.ID == "" || source.Version == "" || source.Origin == "" {
			return errInvalidConsoleState("accepted package source is incomplete")
		}
	}
	for id, link := range links {
		if id == "" || link == nil || link.ID != id || link.Change == "" || link.State == "" {
			return errInvalidConsoleState("accepted invite link is incomplete")
		}
	}
	for id, req := range requests {
		if id == "" || req == nil || req.ID != id || req.Requester == "" || req.State == "" {
			return errInvalidConsoleState("accepted access request is incomplete")
		}
	}
	return nil
}

type errInvalidConsoleState string

func (e errInvalidConsoleState) Error() string { return string(e) }

func bytesEqualNonEmpty(a, b []byte) bool {
	return len(a) > 0 && bytes.Equal(a, b)
}

func ClearVerifiedConsoleCacheForTest() {
	verifiedConsoleRing.mu.Lock()
	verifiedConsoleRing.slots = [verifiedConsoleRingSize]verifiedConsoleSnapshot{}
	verifiedConsoleRing.next = 0
	verifiedConsoleRing.mu.Unlock()
}

type consoleNonDirectoryState struct {
	AccessRequests   map[string]*AccessRequest                    `json:"accessRequests,omitempty"`
	Credentials      map[string]runtimeprotocol.CredentialState   `json:"credentials,omitempty"`
	FlowClosures     map[string][]string                          `json:"flowClosures,omitempty"`
	InviteLinks      map[string]*InviteLink                       `json:"inviteLinks,omitempty"`
	Markings         map[string]*platform.Marking                 `json:"markings,omitempty"`
	PackageLibraries map[string]runtimeprotocol.PackageLibrary    `json:"packageLibraries,omitempty"`
	PackageSources   map[string]runtimeprotocol.PackageSource     `json:"packageSources,omitempty"`
	Packages         map[string]*runtimeprotocol.InstalledPackage `json:"packages,omitempty"`
	Policies         map[string]*platform.PolicyRecord            `json:"policies,omitempty"`
	Projects         map[string]*platform.BuildProject            `json:"projects,omitempty"`
	Roles            map[string]*platform.CustomRole              `json:"roles,omitempty"`
	Teams            map[string]*platform.Team                    `json:"teams,omitempty"`
	Tokens           map[string]*Token                            `json:"tokens,omitempty"`
}

type consoleStateDelta struct {
	Access          *consoleNonDirectoryState           `json:"access,omitempty"`
	After           string                              `json:"after"`
	Before          string                              `json:"before"`
	Delta           int                                 `json:"delta"`
	Members         map[string]*platform.Member         `json:"members,omitempty"`
	Profiles        map[string]*runtimeprotocol.Profile `json:"profiles,omitempty"`
	RemovedSubjects []string                            `json:"removedSubjects,omitempty"`
	Subjects        map[string]string                   `json:"subjects,omitempty"`
	Tenant          string                              `json:"tenant"`
}

func isConsoleDeltaJSON(raw []byte) bool {
	i := 0
	for i < len(raw) && (raw[i] == ' ' || raw[i] == '\t' || raw[i] == '\n' || raw[i] == '\r') {
		i++
	}
	if i >= len(raw) || raw[i] != '{' {
		return false
	}
	return bytes.Contains(raw, []byte(`"delta"`))
}

func parseConsoleStateDelta(raw []byte) (consoleStateDelta, bool, error) {
	if !isConsoleDeltaJSON(raw) {
		return consoleStateDelta{}, false, nil
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return consoleStateDelta{}, false, err
	}
	if _, hasDelta := probe["delta"]; !hasDelta {
		return consoleStateDelta{}, false, nil
	}
	var delta consoleStateDelta
	if err := json.Unmarshal(raw, &delta); err != nil {
		return consoleStateDelta{}, true, err
	}
	if delta.Delta != 1 || delta.Before == "" || delta.After == "" || delta.Tenant == "" || !platform.ValidDigest(delta.Before) || !platform.ValidDigest(delta.After) {
		return consoleStateDelta{}, true, errInvalidConsoleState("accepted console delta has invalid header")
	}
	for id, m := range delta.Members {
		if id == "" || m == nil || m.ID != id || m.Tenant != delta.Tenant || m.Roles == nil {
			return consoleStateDelta{}, true, errInvalidConsoleState("accepted console delta has invalid member")
		}
	}
	removed := make(map[string]bool, len(delta.RemovedSubjects))
	for _, s := range delta.RemovedSubjects {
		if s == "" || removed[s] {
			return consoleStateDelta{}, true, errInvalidConsoleState("accepted console delta has invalid removed subject")
		}
		removed[s] = true
	}
	for s, id := range delta.Subjects {
		if s == "" || id == "" || removed[s] {
			return consoleStateDelta{}, true, errInvalidConsoleState("accepted console delta has invalid subject")
		}
	}
	for id, prof := range delta.Profiles {
		if id == "" || prof == nil {
			return consoleStateDelta{}, true, errInvalidConsoleState("accepted console delta has invalid profile")
		}
	}
	if a := delta.Access; a != nil {
		if err := runtimeprotocol.ValidateFlowClosures(a.FlowClosures); err != nil {
			return consoleStateDelta{}, true, err
		}
		for digest, source := range a.PackageSources {
			if digest != source.Digest || !platform.ValidDigest(digest) || source.ID == "" || source.Version == "" || source.Origin == "" {
				return consoleStateDelta{}, true, errInvalidConsoleState("accepted package source is incomplete")
			}
		}
		for id, link := range a.InviteLinks {
			if id == "" || link == nil || link.ID != id || link.Change == "" || link.State == "" {
				return consoleStateDelta{}, true, errInvalidConsoleState("accepted invite link is incomplete")
			}
		}
		for id, req := range a.AccessRequests {
			if id == "" || req == nil || req.ID != id || req.Requester == "" || req.State == "" {
				return consoleStateDelta{}, true, errInvalidConsoleState("accepted access request is incomplete")
			}
		}
	}
	return delta, true, nil
}

func sha256HexBytes(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func verifyPriorDigest(prior json.RawMessage, want string) bool {
	if len(prior) == 0 || want == "" {
		return false
	}
	if sha256HexBytes(prior) == want {
		return true
	}
	got, err := runtimeprotocol.CanonicalDigest(prior)
	return err == nil && got == want
}

func applyConsoleStateDeltaBytes(prior json.RawMessage, delta consoleStateDelta) (json.RawMessage, error) {
	if !verifyPriorDigest(prior, delta.Before) {
		return nil, errInvalidConsoleState("accepted console delta predecessor differs")
	}
	if snap, hit := lookupVerifiedConsole(delta.Tenant, delta.After); hit {
		out, err := snap.materializeBytes()
		if err == nil && sha256HexBytes(out) == delta.After {
			return out, nil
		}
	}
	var state consoleState
	if err := json.Unmarshal(prior, &state); err != nil {
		return nil, err
	}
	if state.Members == nil || state.Subjects == nil {
		return nil, errInvalidConsoleState("accepted directory is incomplete")
	}
	for id, m := range delta.Members {
		cp := clone(m)
		state.Members[id] = &cp
	}
	for _, s := range delta.RemovedSubjects {
		delete(state.Subjects, s)
	}
	for s, id := range delta.Subjects {
		if state.Members[id] == nil {
			return nil, errInvalidConsoleState("accepted console delta subject references unknown member")
		}
		state.Subjects[s] = id
	}
	if len(delta.Profiles) > 0 {
		if state.Profiles == nil {
			state.Profiles = make(map[string]*runtimeprotocol.Profile, len(delta.Profiles))
		}
		for id, prof := range delta.Profiles {
			state.Profiles[id] = cloneProfilePtr(prof)
		}
	}
	if a := delta.Access; a != nil {
		state.AccessRequests = cloneAccessRequestsMap(a.AccessRequests)
		if len(state.AccessRequests) == 0 {
			state.AccessRequests = nil
		}
		state.Credentials = maps.Clone(a.Credentials)
		state.FlowClosures = runtimeprotocol.CloneFlowClosures(a.FlowClosures)
		state.InviteLinks = cloneInviteLinksMap(a.InviteLinks)
		if len(state.InviteLinks) == 0 {
			state.InviteLinks = nil
		}
		authz := cloneAuthzState(platform.AuthorizationState{Markings: a.Markings, Projects: a.Projects, Roles: a.Roles, Policies: a.Policies, Teams: a.Teams})
		state.Markings, state.Projects, state.Roles, state.Policies, state.Teams = authz.Markings, authz.Projects, authz.Roles, authz.Policies, authz.Teams
		pkg := clonePkgState(runtimeprotocol.PackageState{Packages: a.Packages, Sources: a.PackageSources, Libraries: a.PackageLibraries, FlowClosures: a.FlowClosures})
		state.Packages, state.PackageSources, state.PackageLibraries, state.FlowClosures = pkg.Packages, pkg.Sources, pkg.Libraries, pkg.FlowClosures
		state.Tokens = cloneTokensMap(a.Tokens)
		if len(state.Tokens) == 0 {
			state.Tokens = nil
		}
	}
	marshaled, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	canonical, err := runtimeprotocol.AppendCanonicalJSON(make([]byte, 0, len(marshaled)), marshaled)
	if err != nil {
		return nil, err
	}
	if sha256HexBytes(canonical) != delta.After {
		return nil, errInvalidConsoleState("accepted console delta post-state digest differs")
	}
	return canonical, nil
}

const (
	consoleProjectionMemberOwner  = "app-state:platform:member"
	consoleProjectionSubjectOwner = "app-state:platform:subject"
	consoleProjectionProfileOwner = "app-state:platform:profile"
)

type consoleProjectionHeader struct {
	Access     *consoleNonDirectoryState `json:"access,omitempty"`
	Digest     string                    `json:"digest"`
	Projection int                       `json:"projection"`
}

func canonicalJSONValue(v any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return runtimeprotocol.AppendCanonicalJSON(make([]byte, 0, len(raw)), raw)
}

func nonDirectoryFromConsoleState(s consoleState) *consoleNonDirectoryState {
	ac := &consoleNonDirectoryState{
		Credentials: s.Credentials, Projects: s.Projects,
		Packages: s.Packages, PackageSources: s.PackageSources, PackageLibraries: s.PackageLibraries, FlowClosures: s.FlowClosures,
		Markings: s.Markings, Roles: s.Roles, Policies: s.Policies, Teams: s.Teams,
	}
	if len(s.Tokens) > 0 {
		ac.Tokens = s.Tokens
	}
	if len(s.InviteLinks) > 0 {
		ac.InviteLinks = s.InviteLinks
	}
	if len(s.AccessRequests) > 0 {
		ac.AccessRequests = s.AccessRequests
	}
	return ac
}

func (d *Console) nonDirectoryStateLocked() *consoleNonDirectoryState {
	policies, packages := d.ConsolePolicies.SnapshotState(), d.ConsolePackages.SnapshotState()
	ac := &consoleNonDirectoryState{
		Credentials: d.Credentials.SnapshotState(), Projects: policies.Projects,
		Packages: packages.Packages, PackageSources: packages.Sources, PackageLibraries: packages.Libraries, FlowClosures: packages.FlowClosures,
		Markings: policies.Markings, Roles: policies.Roles, Policies: policies.Policies, Teams: policies.Teams,
	}
	if len(d.tokens) > 0 {
		ac.Tokens = cloneTokensMap(d.tokens)
	}
	if len(d.inviteLinks) > 0 {
		ac.InviteLinks = cloneInviteLinksMap(d.inviteLinks)
	}
	if len(d.accessRequests) > 0 {
		ac.AccessRequests = cloneAccessRequestsMap(d.accessRequests)
	}
	return ac
}

func (d *Console) StorageStateValues() ([]runtimeprotocol.StateProjectionValue, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	digest, err := d.computeAcceptedDigestLocked()
	if err != nil {
		return nil, err
	}
	headerRaw, err := canonicalJSONValue(consoleProjectionHeader{
		Access:     d.nonDirectoryStateLocked(),
		Digest:     digest,
		Projection: 1,
	})
	if err != nil {
		return nil, err
	}
	out := make([]runtimeprotocol.StateProjectionValue, 0, 1+d.members.Len()+d.subjects.Len()+d.profiles.Len())
	out = append(out, runtimeprotocol.StateProjectionValue{Owner: "app-state", Key: PlatformApp, Image: headerRaw})
	for id, m := range d.members.All() {
		raw, err := canonicalJSONValue(m)
		if err != nil {
			return nil, err
		}
		out = append(out, runtimeprotocol.StateProjectionValue{Owner: consoleProjectionMemberOwner, Key: id, Image: raw})
	}
	for s, id := range d.subjects.All() {
		raw, err := canonicalJSONValue(id)
		if err != nil {
			return nil, err
		}
		out = append(out, runtimeprotocol.StateProjectionValue{Owner: consoleProjectionSubjectOwner, Key: s, Image: raw})
	}
	for id, p := range d.profiles.All() {
		raw, err := canonicalJSONValue(p)
		if err != nil {
			return nil, err
		}
		out = append(out, runtimeprotocol.StateProjectionValue{Owner: consoleProjectionProfileOwner, Key: id, Image: raw})
	}
	return out, nil
}

func parseProjectionHeader(raw json.RawMessage) (consoleProjectionHeader, bool) {
	if !bytes.Contains(raw, []byte(`"projection"`)) {
		return consoleProjectionHeader{}, false
	}
	var hdr consoleProjectionHeader
	if json.Unmarshal(raw, &hdr) != nil || hdr.Projection != 1 || hdr.Digest == "" {
		return consoleProjectionHeader{}, false
	}
	return hdr, true
}

func applyConsoleProjectionHeader(prior json.RawMessage, delta consoleStateDelta) (json.RawMessage, error) {
	hdr, ok := parseProjectionHeader(prior)
	if !ok {
		return applyConsoleStateDeltaBytes(prior, delta)
	}
	if hdr.Digest != delta.Before {
		return nil, errInvalidConsoleState("accepted console delta predecessor differs")
	}
	hdr.Digest = delta.After
	if delta.Access != nil {
		hdr.Access = delta.Access
	}
	if hdr.Access == nil {
		hdr.Access = &consoleNonDirectoryState{}
	}
	return canonicalJSONValue(hdr)
}

func ResolveAcceptedStateProjection(app string, image json.RawMessage) ([]runtimeprotocol.StateProjectionValue, func(json.RawMessage) (json.RawMessage, error), bool, error) {
	if app != PlatformApp {
		return nil, nil, false, nil
	}
	delta, isDelta, err := parseConsoleStateDelta(image)
	if err != nil {
		return nil, nil, false, err
	}
	if isDelta {
		values := make([]runtimeprotocol.StateProjectionValue, 0, len(delta.Members)+len(delta.RemovedSubjects)+len(delta.Subjects)+len(delta.Profiles))
		for id, m := range delta.Members {
			raw, err := canonicalJSONValue(m)
			if err != nil {
				return nil, nil, false, err
			}
			values = append(values, runtimeprotocol.StateProjectionValue{Owner: consoleProjectionMemberOwner, Key: id, Image: raw})
		}
		for _, s := range delta.RemovedSubjects {
			values = append(values, runtimeprotocol.StateProjectionValue{Owner: consoleProjectionSubjectOwner, Key: s, Image: json.RawMessage("null")})
		}
		for s, id := range delta.Subjects {
			raw, err := canonicalJSONValue(id)
			if err != nil {
				return nil, nil, false, err
			}
			values = append(values, runtimeprotocol.StateProjectionValue{Owner: consoleProjectionSubjectOwner, Key: s, Image: raw})
		}
		for id, p := range delta.Profiles {
			raw, err := canonicalJSONValue(p)
			if err != nil {
				return nil, nil, false, err
			}
			values = append(values, runtimeprotocol.StateProjectionValue{Owner: consoleProjectionProfileOwner, Key: id, Image: raw})
		}
		return values, func(prior json.RawMessage) (json.RawMessage, error) {
			return applyConsoleProjectionHeader(prior, delta)
		}, true, nil
	}
	var state consoleState
	if err := json.Unmarshal(image, &state); err != nil {
		return nil, nil, false, err
	}
	if state.Members == nil || state.Subjects == nil {
		return nil, nil, false, nil
	}
	digest, err := runtimeprotocol.CanonicalDigest(image)
	if err != nil {
		return nil, nil, false, err
	}
	headerRaw, err := canonicalJSONValue(consoleProjectionHeader{
		Access:     nonDirectoryFromConsoleState(state),
		Digest:     digest,
		Projection: 1,
	})
	if err != nil {
		return nil, nil, false, err
	}
	values := make([]runtimeprotocol.StateProjectionValue, 0, 1+len(state.Members)+len(state.Subjects)+len(state.Profiles))
	values = append(values, runtimeprotocol.StateProjectionValue{Owner: "app-state", Key: PlatformApp, Image: headerRaw})
	for id, m := range state.Members {
		raw, err := canonicalJSONValue(m)
		if err != nil {
			return nil, nil, false, err
		}
		values = append(values, runtimeprotocol.StateProjectionValue{Owner: consoleProjectionMemberOwner, Key: id, Image: raw})
	}
	for s, id := range state.Subjects {
		raw, err := canonicalJSONValue(id)
		if err != nil {
			return nil, nil, false, err
		}
		values = append(values, runtimeprotocol.StateProjectionValue{Owner: consoleProjectionSubjectOwner, Key: s, Image: raw})
	}
	for id, p := range state.Profiles {
		raw, err := canonicalJSONValue(p)
		if err != nil {
			return nil, nil, false, err
		}
		values = append(values, runtimeprotocol.StateProjectionValue{Owner: consoleProjectionProfileOwner, Key: id, Image: raw})
	}
	return values, nil, true, nil
}

func ResolveAcceptedStateDelta(app string, image json.RawMessage) (func(json.RawMessage) (json.RawMessage, error), bool, error) {
	if app != PlatformApp {
		return nil, false, nil
	}
	delta, isDelta, err := parseConsoleStateDelta(image)
	if err != nil {
		return nil, false, err
	}
	if !isDelta {
		return nil, false, nil
	}
	return func(prior json.RawMessage) (json.RawMessage, error) {
		return applyConsoleStateDeltaBytes(prior, delta)
	}, true, nil
}

func (d *Console) hasPendingDeltaLocked() bool {
	return len(d.deltaMembers) > 0 || len(d.deltaSubjects) > 0 || len(d.deltaProfiles) > 0 || d.nonDirectoryDirty
}

func (d *Console) ensureAcceptedStateLocked() (json.RawMessage, string, error) {
	if d.acceptedState == nil {
		raw, digest, err := d.buildAcceptedStateLocked()
		if err != nil {
			return nil, "", err
		}
		d.acceptedState = raw
		d.acceptedDigest = digest
	} else if d.acceptedDigest == "" {
		d.acceptedDigest = sha256HexBytes(d.acceptedState)
	}
	return d.acceptedState, d.acceptedDigest, nil
}
