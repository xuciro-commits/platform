package kernel

import (
	"fmt"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"platformserver/kernel/acceptedformat"
	"platformserver/kernel/protocol"
	"platformserver/platform"
)

const (
	NoticesKept             = 2000
	MemberNoticesGuaranteed = 32
)

func passiveCategory(cat string) bool {
	return cat == "" || cat == protocol.NotificationSystem
}

func evictNoticeIndex(notices []platform.Notification) int {
	counts := make(map[string]int, 64)
	for _, n := range notices {
		counts[n.Member]++
	}
	for i, n := range notices {
		if counts[n.Member] > MemberNoticesGuaranteed && n.Read {
			return i
		}
	}
	for i, n := range notices {
		if counts[n.Member] > MemberNoticesGuaranteed && passiveCategory(n.Category) {
			return i
		}
	}
	for i, n := range notices {
		if counts[n.Member] > MemberNoticesGuaranteed {
			return i
		}
	}
	for i, n := range notices {
		if n.Read {
			return i
		}
	}
	for i, n := range notices {
		if passiveCategory(n.Category) {
			return i
		}
	}
	return 0
}

func trimNotices(notices []platform.Notification) []platform.Notification {
	if len(notices) <= NoticesKept {
		return notices
	}
	out := slices.Clone(notices)
	for len(out) > NoticesKept {
		idx := evictNoticeIndex(out)
		out = slices.Delete(out, idx, idx+1)
	}
	return out
}

type NoticeBoard struct {
	mu  sync.Mutex
	all []platform.Notification
	seq int
	ver int64
}

func (b *NoticeBoard) Version() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ver
}

func (b *NoticeBoard) State() ([]platform.Notification, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.all), b.seq
}

func (b *NoticeBoard) Restore(all []platform.Notification, seq int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.all, b.seq = all, seq
	b.ver++
}

func (b *NoticeBoard) Post(n platform.Notification, member string) (platform.Notification, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n.Key != "" && slices.ContainsFunc(b.all, func(x platform.Notification) bool { return x.Member == member && x.App == n.App && x.Key == n.Key }) {
		return n, false
	}
	b.seq++
	b.ver++
	n.ID, n.Member = fmt.Sprintf("n-%d", b.seq), member
	b.all = trimNotices(append(b.all, n))
	return n, true
}

func (b *NoticeBoard) ForMember(member string) []platform.Notification {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []platform.Notification{}
	for i := len(b.all) - 1; i >= 0; i-- {
		if n := b.all[i]; n.Member == member {
			if n.Category == "" {
				n.Category = protocol.NotificationSystem
			}
			out = append(out, n)
		}
	}
	return out
}

func (b *NoticeBoard) Owner(id string) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := slices.IndexFunc(b.all, func(x platform.Notification) bool { return x.ID == id })
	if i < 0 {
		return "", false
	}
	return b.all[i].Member, true
}

func (b *NoticeBoard) MarkRead(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if i := slices.IndexFunc(b.all, func(x platform.Notification) bool { return x.ID == id }); i >= 0 && !b.all[i].Read {
		b.all[i].Read = true
		b.ver++
	}
}

func (b *NoticeBoard) MarkKeysRead(app string, keys []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, n := range b.all {
		if n.App == app && slices.Contains(keys, n.Key) && !b.all[i].Read {
			b.all[i].Read = true
			b.ver++
		}
	}
}

func (b *NoticeBoard) Decide(c platform.Caller, s *pb.Submission, _ time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	id := s.GetTarget().GetId()
	owner, found := b.Owner(id)
	if !found {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	if owner != c.ID {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	return func(*pb.ChangeRecord) { b.MarkRead(id) }, nil
}

func (b *NoticeBoard) Apply(n *acceptedformat.Notices) (int, []platform.Effect) {
	if n == nil {
		return 0, nil
	}
	b.Restore(slices.Clone(n.Notices), n.Seq)
	return n.Seq - n.Base, slices.Clone(n.Effects)
}

type NoticeDraft struct {
	priorIDs map[string]bool
	readIDs  []string
	notices  []platform.Notification
	base     int
	seq      int
	before   string
	effects  []platform.Effect
}

func (b *NoticeBoard) Draft() *NoticeDraft {
	all, seq := b.State()
	prior := make(map[string]bool, len(all))
	for _, n := range all {
		prior[n.ID] = !n.Read
	}
	return &NoticeDraft{priorIDs: prior, notices: all, base: seq, seq: seq}
}

func (d *NoticeDraft) touch() {
	if d.before == "" {
		d.before, _ = protocol.CanonicalDigest(d.notices)
	}
}

func (d *NoticeDraft) Changed() bool { return d.before != "" }

func (d *NoticeDraft) Clone() *NoticeDraft {
	fork := *d
	fork.notices = slices.Clone(d.notices)
	fork.effects = slices.Clone(d.effects)
	fork.readIDs = slices.Clone(d.readIDs)
	if d.priorIDs != nil {
		fork.priorIDs = make(map[string]bool, len(d.priorIDs))
		for k, v := range d.priorIDs {
			fork.priorIDs[k] = v
		}
	}
	return &fork
}

func (d *NoticeDraft) recordRead(id string) {
	if d.priorIDs[id] && !slices.Contains(d.readIDs, id) {
		d.readIDs = append(d.readIDs, id)
	}
}

func (d *NoticeDraft) Add(n platform.Notification, read bool) (platform.Notification, bool) {
	if n.Key != "" && slices.ContainsFunc(d.notices, func(x platform.Notification) bool {
		return x.Member == n.Member && x.App == n.App && x.Key == n.Key
	}) {
		return n, false
	}
	d.touch()
	d.seq++
	n.ID, n.Read = fmt.Sprintf("n-%d", d.seq), read
	d.notices = append(d.notices, n)
	return n, true
}

func (d *NoticeDraft) Mail(effects ...platform.Effect) {
	for _, x := range effects {
		if x.ID != "" && slices.ContainsFunc(d.effects, func(cur platform.Effect) bool { return cur.ID == x.ID }) {
			continue
		}
		d.effects = append(d.effects, x)
	}
}

func (d *NoticeDraft) Owner(id string) (string, bool) {
	i := slices.IndexFunc(d.notices, func(x platform.Notification) bool { return x.ID == id })
	if i < 0 {
		return "", false
	}
	return d.notices[i].Member, true
}

func (d *NoticeDraft) MarkRead(id string) {
	if i := slices.IndexFunc(d.notices, func(x platform.Notification) bool { return x.ID == id }); i >= 0 {
		d.touch()
		if !d.notices[i].Read {
			d.recordRead(id)
		}
		d.notices[i].Read = true
	}
}

func (d *NoticeDraft) Seen(app string, keys []string) {
	for i, n := range d.notices {
		if n.App == app && slices.Contains(keys, n.Key) && !n.Read {
			d.touch()
			d.recordRead(n.ID)
			d.notices[i].Read = true
		}
	}
}

func (d *NoticeDraft) Saved() *acceptedformat.Notices {
	if !d.Changed() {
		return nil
	}
	trimmed := trimNotices(d.notices)
	kept := make(map[string]bool, len(trimmed))
	for _, x := range trimmed {
		kept[x.ID] = true
	}
	var evictedReads []string
	for _, id := range d.readIDs {
		if !kept[id] {
			evictedReads = append(evictedReads, id)
		}
	}
	slices.Sort(evictedReads)
	return &acceptedformat.Notices{
		Base:    d.base,
		Seq:     d.seq,
		Before:  d.before,
		ReadIDs: evictedReads,
		Notices: trimmed,
		Effects: slices.Clone(d.effects),
	}
}

func parseNoticeSeq(id string) (int, bool) {
	raw, ok := strings.CutPrefix(id, "n-")
	if !ok || raw == "" {
		return 0, false
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 || fmt.Sprintf("n-%d", n) != id {
		return 0, false
	}
	return n, true
}

func (b *NoticeBoard) Check(n *acceptedformat.Notices) error {
	if n == nil {
		return nil
	}
	current, seq := b.State()
	before, err := protocol.CanonicalDigest(current)
	if err != nil || n.Base != seq || n.Before != before || n.Seq < n.Base || len(n.Notices) > NoticesKept {
		return fmt.Errorf("notification result predecessor differs")
	}
	ids := map[string]bool{}
	prior := map[string]platform.Notification{}
	for _, x := range current {
		prior[x.ID] = x
	}
	var addedNotices []platform.Notification
	prevNewSeq := n.Base
	for _, x := range n.Notices {
		if x.ID == "" || x.App == "" || x.Member == "" || x.At.IsZero() || ids[x.ID] {
			return fmt.Errorf("notification result has an invalid notification")
		}
		ids[x.ID] = true
		if p, ok := prior[x.ID]; ok {
			p.Read = x.Read
			if p != x || prior[x.ID].Read && !x.Read {
				return fmt.Errorf("notification result rewrites an existing notice")
			}
		} else {
			num, ok := parseNoticeSeq(x.ID)
			if !ok || num <= prevNewSeq || num > n.Seq {
				return fmt.Errorf("notification result numbering differs")
			}
			prevNewSeq = num
			addedNotices = append(addedNotices, x)
		}
	}
	readEvicted := map[string]bool{}
	for i, id := range n.ReadIDs {
		p, ok := prior[id]
		if !ok || p.Read || ids[id] || readEvicted[id] || (i > 0 && n.ReadIDs[i-1] >= id) {
			return fmt.Errorf("notification result has invalid evicted read state")
		}
		readEvicted[id] = true
	}
	allocated := n.Seq - n.Base
	if len(addedNotices) > allocated {
		return fmt.Errorf("notification result omits an allocated notice")
	}
	if len(current)+allocated <= NoticesKept && (len(addedNotices) != allocated || len(n.ReadIDs) != 0) {
		return fmt.Errorf("notification result omits an allocated notice")
	}
	expected := slices.Clone(current)
	for i, x := range expected {
		if readEvicted[x.ID] {
			expected[i].Read = true
		} else if found := slices.IndexFunc(n.Notices, func(cand platform.Notification) bool { return cand.ID == x.ID }); found >= 0 {
			expected[i].Read = n.Notices[found].Read
		}
	}
	expected = trimNotices(append(expected, addedNotices...))
	if !reflect.DeepEqual(expected, n.Notices) {
		return fmt.Errorf("notification result omits or reorders existing notices")
	}
	effectIDs := map[string]bool{}
	for _, effect := range n.Effects {
		if effect.ID == "" || effect.Endpoint == "" || effect.State != "pending" || effect.At.IsZero() || effectIDs[effect.ID] {
			return fmt.Errorf("notification result has an invalid mail intent")
		}
		effectIDs[effect.ID] = true
	}
	return nil
}
