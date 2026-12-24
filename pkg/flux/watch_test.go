package flux

import (
	"context"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8stypes "k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"

	resource "github.com/omniviewdev/plugin-sdk/pkg/resource/v2"
)

// recorder is a source emitter that keeps what the host would be told.
type recorder struct {
	mu        sync.Mutex
	snapshot  []resource.SourceObservation
	ended     bool
	continuty string
	changes   []resource.SourceChange
	resets    []string
}

func (r *recorder) Snapshot(_ context.Context, o []resource.SourceObservation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.snapshot = append(r.snapshot, o...)
	return nil
}
func (r *recorder) EndSnapshot(_ context.Context, _ resource.SourceCoverage, continuity string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ended, r.continuty = true, continuity
	return nil
}
func (r *recorder) Changes(_ context.Context, c []resource.SourceChange, _ *resource.SourceCoverage) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.changes = append(r.changes, c...)
	return nil
}
func (r *recorder) Reset(_ context.Context, reason, _ string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.resets = append(r.resets, reason)
	return nil
}
func (r *recorder) state() (snapshot int, ended bool, changes []resource.SourceChange) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.snapshot), r.ended, append([]resource.SourceChange(nil), r.changes...)
}

func kustomization(name, rv, uid string, suspended bool) *unstructured.Unstructured {
	o := object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "apps", name, map[string]any{"suspend": suspended}, readyStatus("True"))
	o.SetResourceVersion(rv)
	o.SetUID(k8stypes.UID(uid))
	return o
}

// withListVersion makes the fake's lists carry a resourceVersion, as a cluster's do.
func withListVersion(fake *dynamicfake.FakeDynamicClient) {
	fake.PrependReactor("list", "kustomizations", func(a clienttesting.Action) (bool, runtime.Object, error) {
		obj, err := fake.Tracker().List(kustomizationGVR, schema.GroupVersionKind{Group: groupKustomize, Version: "v1", Kind: "Kustomization"}, a.GetNamespace())
		if err != nil {
			return true, nil, err
		}
		list := obj.(*unstructured.UnstructuredList)
		list.SetResourceVersion("10")
		return true, list, nil
	})
}

func startSource(t *testing.T, c *fluxClient, rec *recorder, req resource.SourceRequest) {
	t.Helper()
	relistDelay = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = source(ctx, c, "Kustomization", req, rec) }()
	t.Cleanup(func() { cancel(); <-done })
}

func sourceRequest() resource.SourceRequest {
	return resource.SourceRequest{
		Target:         resource.ReadTarget{Provider: providerID, Authority: "test", Type: "flux::v1::Kustomization", Representation: representationID},
		Representation: nativeRepresentation(),
		Limits:         resource.SourceLimits{MaxBatchItems: 100},
	}
}

func kinds(changes []resource.SourceChange) []string {
	out := make([]string, len(changes))
	for i, c := range changes {
		out[i] = c.Kind
		if c.Reference != nil {
			out[i] += ":" + c.Reference.Address.ID
		} else if c.Observation != nil {
			out[i] += ":" + c.Observation.Record.Reference.Address.ID
		}
	}
	return out
}

func TestWatchDeliversAddModifyDelete(t *testing.T) {
	c, fake := fakeClient(t, kustomization("one", "5", "uid-1", false))
	withListVersion(fake)
	fw := watch.NewRaceFreeFake()
	fake.PrependWatchReactor("kustomizations", func(clienttesting.Action) (bool, watch.Interface, error) { return true, fw, nil })
	rec := &recorder{}
	startSource(t, c, rec, sourceRequest())
	waitFor(t, func() bool { n, ended, _ := rec.state(); return n == 1 && ended })
	if rec.continuty != resource.ContinuityBestEffort {
		t.Fatalf("continuity=%q", rec.continuty)
	}
	// The snapshot's record carries the object's identity.
	ref := rec.snapshot[0].Record.Reference
	if ref.Incarnation == nil || *ref.Incarnation != "uid-1" || rec.snapshot[0].Record.SourceRevision == nil || *rec.snapshot[0].Record.SourceRevision != "5" {
		t.Fatalf("identity: %+v rev=%v", ref, rec.snapshot[0].Record.SourceRevision)
	}

	fw.Add(kustomization("two", "11", "uid-2", false))
	fw.Modify(kustomization("one", "12", "uid-1", true))
	fw.Delete(kustomization("two", "13", "uid-2", false))
	waitFor(t, func() bool { _, _, ch := rec.state(); return len(ch) == 3 })
	_, _, changes := rec.state()
	want := []string{"upsert:apps/two", "upsert:apps/one", "remove:apps/two"}
	got := kinds(changes)
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("changes=%v want %v", got, want)
		}
	}
	if rm := changes[2]; rm.SourceRevision == nil || *rm.SourceRevision != "13" || rm.Reference.Incarnation == nil || *rm.Reference.Incarnation != "uid-2" {
		t.Fatalf("remove lacks identity: %+v", rm)
	}
}

func TestExpiredWatchRelistsAndRemovesWhatVanished(t *testing.T) {
	c, fake := fakeClient(t, kustomization("one", "5", "uid-1", false), kustomization("gone", "6", "uid-2", false))
	withListVersion(fake)
	var mu sync.Mutex
	var watchers []*watch.RaceFreeFakeWatcher
	fake.PrependWatchReactor("kustomizations", func(clienttesting.Action) (bool, watch.Interface, error) {
		mu.Lock()
		defer mu.Unlock()
		fw := watch.NewRaceFreeFake()
		watchers = append(watchers, fw)
		return true, fw, nil
	})
	rec := &recorder{}
	startSource(t, c, rec, sourceRequest())
	waitFor(t, func() bool { n, ended, _ := rec.state(); return n == 2 && ended })
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(watchers) == 1 })

	// The object goes while nobody watches, and the server then says the version is too old.
	if err := fake.Resource(kustomizationGVR).Namespace("apps").Delete(context.Background(), "gone", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	watchers[0].Error(&metav1.Status{Status: metav1.StatusFailure, Code: 410, Reason: metav1.StatusReasonExpired, Message: "too old"})
	mu.Unlock()

	waitFor(t, func() bool { _, _, ch := rec.state(); return len(ch) == 1 })
	_, _, changes := rec.state()
	if got := kinds(changes); got[0] != "remove:apps/gone" {
		t.Fatalf("changes=%v", got)
	}
	// And it watches again after the relist.
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(watchers) == 2 })
}

func TestControllerThatStopsMatchingIsRemoved(t *testing.T) {
	flux := object("apps/v1", "Deployment", controllerNamespace, "source-controller", map[string]any{"replicas": int64(1)}, nil)
	flux.SetLabels(map[string]string{"app.kubernetes.io/part-of": "flux"})
	flux.SetResourceVersion("5")
	c, fake := fakeClient(t, flux)
	fake.PrependReactor("list", "deployments", func(a clienttesting.Action) (bool, runtime.Object, error) {
		obj, err := fake.Tracker().List(deploymentsGVR, schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}, a.GetNamespace())
		if err != nil {
			return true, nil, err
		}
		list := obj.(*unstructured.UnstructuredList)
		list.SetResourceVersion("10")
		return true, list, nil
	})
	fw := watch.NewRaceFreeFake()
	fake.PrependWatchReactor("deployments", func(clienttesting.Action) (bool, watch.Interface, error) { return true, fw, nil })
	rec := &recorder{}
	relistDelay = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	req := sourceRequest()
	req.Target.Type = typeController
	go func() { defer close(done); _ = source(ctx, c, kindController, req, rec) }()
	t.Cleanup(func() { cancel(); <-done })
	waitFor(t, func() bool { n, ended, _ := rec.state(); return n == 1 && ended })

	relabelled := flux.DeepCopy()
	relabelled.SetLabels(nil)
	relabelled.SetResourceVersion("11")
	fw.Modify(relabelled)
	waitFor(t, func() bool { _, _, ch := rec.state(); return len(ch) == 1 })
	if _, _, ch := rec.state(); ch[0].Kind != resource.SourceChangeRemove {
		t.Fatalf("changes=%v", kinds(ch))
	}
}

func TestPointReadWatchesOneObjectByName(t *testing.T) {
	c, fake := fakeClient(t, kustomization("one", "5", "uid-1", false), kustomization("two", "6", "uid-2", false))
	withListVersion(fake)
	var mu sync.Mutex
	var selectors []string
	fake.PrependWatchReactor("kustomizations", func(a clienttesting.Action) (bool, watch.Interface, error) {
		mu.Lock()
		defer mu.Unlock()
		selectors = append(selectors, a.(clienttesting.WatchAction).GetWatchRestrictions().Fields.String())
		return true, watch.NewRaceFreeFake(), nil
	})
	req := sourceRequest()
	req.Point = &resource.ResourceAddress{Provider: providerID, Type: "flux::v1::Kustomization", ID: "apps/one", Scope: []resource.ScopeEntry{}}
	rec := &recorder{}
	startSource(t, c, rec, req)
	waitFor(t, func() bool { n, ended, _ := rec.state(); return ended && n == 1 })
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(selectors) > 0 })
	mu.Lock()
	defer mu.Unlock()
	if selectors[0] != "metadata.name=one" {
		t.Fatalf("selectors=%v", selectors)
	}
}

func TestScopeNarrowsEnumerateAndGet(t *testing.T) {
	c, _ := fakeClient(t, kustomization("one", "5", "uid-1", false), object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "other", "two", nil, nil))
	in := func(dim string, values ...string) resource.QueryScope {
		return resource.QueryScope{{Dimension: dim, Match: resource.ScopeOneOf, Values: &values}}
	}
	page, err := enumerate(context.Background(), c, "Kustomization", resource.EnumerateRequest{Target: resource.ReadTarget{Type: "flux::v1::Kustomization", Scope: in(DimensionNamespace, "other")}})
	if err != nil || len(page.Records) != 1 || page.Records[0].Reference.Address.ID != "other/two" {
		t.Fatalf("page=%+v err=%v", page.Records, err)
	}
	page, err = enumerate(context.Background(), c, "Kustomization", resource.EnumerateRequest{Target: resource.ReadTarget{Type: "flux::v1::Kustomization", Scope: in(DimensionID, "apps/one", "other/two")}})
	if err != nil || len(page.Records) != 2 {
		t.Fatalf("page=%+v err=%v", page.Records, err)
	}
	page, _ = enumerate(context.Background(), c, "Kustomization", resource.EnumerateRequest{Target: resource.ReadTarget{Type: "flux::v1::Kustomization", Scope: in(DimensionNamespace)}})
	if len(page.Records) != 0 {
		t.Fatalf("an empty selection matched %d", len(page.Records))
	}
}

func TestGetRefusesAnotherIncarnation(t *testing.T) {
	c, _ := fakeClient(t, kustomization("one", "5", "uid-1", false))
	stale := "uid-old"
	ref := reference(providerID, "x", "flux::v1::Kustomization", "apps/one")
	ref.Incarnation = &stale
	if _, err := getRecord(context.Background(), c, "Kustomization", resource.GetRequest{Reference: ref}); resource.ErrorCode(err) != "NOT_FOUND" {
		t.Fatalf("err=%v", err)
	}
	fresh := "uid-1"
	ref.Incarnation = &fresh
	rec, err := getRecord(context.Background(), c, "Kustomization", resource.GetRequest{Reference: ref})
	if err != nil || rec.SourceRevision == nil || *rec.SourceRevision != "5" {
		t.Fatalf("rec=%+v err=%v", rec, err)
	}
}
