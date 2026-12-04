package publication

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"platformserver/platform"
)

func TestDescribeCacheAnswersSameContentOnceAndCopies(t *testing.T) {
	cache := NewDescribeCache()
	asset := platform.ReleaseAsset{Ref: platform.AssetRef{App: "crm", Kind: platform.AssetQuery, Name: "open"}, SourceVersion: "1", Body: json.RawMessage(`{"name":"open"}`)}
	calls := 0
	fresh := func() (platform.Dependencies, error) {
		calls++
		return platform.Dependencies{Ref: asset.Ref, Requires: []platform.AssetRef{{App: "crm", Kind: platform.AssetObject, Name: "crm.lead"}}, Provides: []platform.Capability{{Kind: "query", Name: "open", Roles: []string{"salesrep"}}}}, nil
	}
	first, err := cache.describe(asset, false, fresh)
	if err != nil {
		t.Fatal(err)
	}
	first.Requires[0].Name = "changed"
	first.Provides[0].Roles[0] = "changed"
	second, _ := cache.describe(asset, false, fresh)
	if calls != 1 {
		t.Fatalf("same content described %d times, want once", calls)
	}
	if second.Requires[0].Name != "crm.lead" || second.Provides[0].Roles[0] != "salesrep" {
		t.Fatalf("a caller's change reached the cached answer: %+v", second)
	}

	edited := asset
	edited.Body = json.RawMessage(`{"name":"open","by":"owner"}`)
	cache.describe(edited, false, fresh)
	cache.describe(asset, true, fresh)
	moved := asset
	moved.Requires = []platform.AssetRef{{App: "crm", Kind: platform.AssetObject, Name: "crm.deal"}}
	cache.describe(moved, false, fresh)
	if calls != 4 {
		t.Fatalf("body, historical and requires must each miss the cache: %d calls", calls)
	}

	platform.HostApp("describe-cache-test-app")
	cache.describe(asset, false, fresh)
	if calls != 5 {
		t.Fatalf("a newly hosted app must miss the cache: %d calls", calls)
	}
}

func TestDescribeCacheKeepsRefusals(t *testing.T) {
	cache := NewDescribeCache()
	asset := platform.ReleaseAsset{Ref: platform.AssetRef{App: "crm", Kind: platform.AssetQuery, Name: "bad"}, Body: json.RawMessage(`{}`)}
	calls := 0
	fresh := func() (platform.Dependencies, error) { calls++; return platform.Dependencies{}, errors.New("refused") }
	for range 2 {
		if _, err := cache.describe(asset, false, fresh); err == nil || err.Error() != "refused" {
			t.Fatalf("refusal not kept: %v", err)
		}
	}
	if calls != 1 {
		t.Fatalf("refusal described %d times, want once", calls)
	}
}

func TestDescribeWithAndWithoutCacheAgree(t *testing.T) {
	asset := platform.ReleaseAsset{Ref: platform.AssetRef{App: "crm", Kind: platform.AssetLinkType, Name: "lead-deal"}, Body: json.RawMessage(`{"name":"lead-deal"}`)}
	plain, plainErr := Resolver{}.describeAsset(asset, false)
	cached := Resolver{Describes: NewDescribeCache()}
	for range 2 {
		got, err := cached.describeAsset(asset, false)
		if (err == nil) != (plainErr == nil) || !slices.Equal(got.Requires, plain.Requires) {
			t.Fatalf("cached answer %+v %v differs from %+v %v", got, err, plain, plainErr)
		}
	}
}

func TestDescribeCacheFreezeAndPublishedBundleCopySlices(t *testing.T) {
	resolver := Resolver{Describes: NewDescribeCache()}
	asset := platform.ReleaseAsset{
		Ref:             platform.AssetRef{App: "crm", Kind: platform.AssetObject, Name: "crm.lead"},
		SourceVersion:   "1",
		ContractVersion: 1,
		Body:            json.RawMessage(`{"name":"lead"}`),
	}
	freezeCalls := 0
	frozen1, err := resolver.FreezeAsset(asset, func() (platform.ReleaseAsset, error) {
		freezeCalls++
		out := asset
		out.Requires = []platform.AssetRef{{App: "party", Kind: platform.AssetObject, Name: "party.organization"}}
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	frozen1.Body[0] = 'X'
	frozen1.Requires[0].Name = "mutated"
	frozen2, err := resolver.FreezeAsset(asset, func() (platform.ReleaseAsset, error) {
		freezeCalls++
		return asset, nil
	})
	if err != nil || freezeCalls != 1 || string(frozen2.Body) != `{"name":"lead"}` || frozen2.Requires[0].Name != "party.organization" {
		t.Fatalf("freeze cache did not isolate caller mutations: calls=%d got=%+v err=%v", freezeCalls, frozen2, err)
	}

	bundleCalls := 0
	bundle1, err := resolver.PublishedBundle("object", "1", "LEAD", `{"id":"LEAD","name":"lead"}`, func() ([]platform.ReleaseAsset, error) {
		bundleCalls++
		return []platform.ReleaseAsset{asset}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	bundle1[0].Body[0] = 'Y'
	bundle2, err := resolver.PublishedBundle("object", "1", "LEAD", `{"id":"LEAD","name":"lead"}`, func() ([]platform.ReleaseAsset, error) {
		bundleCalls++
		return nil, errors.New("unexpected rebuild")
	})
	if err != nil || bundleCalls != 1 || string(bundle2[0].Body) != `{"name":"lead"}` {
		t.Fatalf("bundle cache did not isolate caller mutations: calls=%d got=%+v err=%v", bundleCalls, bundle2, err)
	}
}
