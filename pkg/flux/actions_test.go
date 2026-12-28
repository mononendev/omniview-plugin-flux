package flux

import (
	"context"
	"strings"
	"testing"
	"time"

	resource "github.com/omniviewdev/plugin-sdk/pkg/resource/v2"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func actionRequest(t *testing.T, typ, id, action string, input map[string]any) resource.ActionRequest {
	t.Helper()
	value, err := resource.ValueFromNative(input)
	if err != nil {
		t.Fatal(err)
	}
	return resource.ActionRequest{Reference: reference(providerID, "x", typ, id), Action: action, Input: value}
}

func TestSuspendSendsOnlyTheSuspendMergePatch(t *testing.T) {
	c, fake := fakeClient(t, object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "apps", "web", map[string]any{"suspend": false}, readyStatus("True")))
	_, err := runInstanceAction(context.Background(), c, "Kustomization", actionRequest(t, "flux::v1::Kustomization", "apps/web", actionSuspend, map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	if got := patches(fake); len(got) != 1 || got[0] != `kustomizations/web {"spec":{"suspend":true}}` {
		t.Fatalf("patches=%v", got)
	}
	spec := mustGet(t, c, "Kustomization", "apps", "web")["spec"].(map[string]any)
	if spec["suspend"] != true {
		t.Fatalf("spec=%v", spec)
	}
}

func TestReconcileSetsTheRequestAnnotation(t *testing.T) {
	c, fake := fakeClient(t, object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "apps", "web", map[string]any{}, readyStatus("True")))
	out, err := runInstanceAction(context.Background(), c, "Kustomization", actionRequest(t, "flux::v1::Kustomization", "apps/web", actionReconcile, map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	got := patches(fake)
	if len(got) != 1 || !strings.HasPrefix(got[0], `kustomizations/web {"metadata":{"annotations":{"reconcile.fluxcd.io/requestedAt":"`) {
		t.Fatalf("patches=%v", got)
	}
	annotations := mustGet(t, c, "Kustomization", "apps", "web")["metadata"].(map[string]any)["annotations"].(map[string]any)
	stamp, _ := annotations[reconcileAnnotation].(string)
	if stamp == "" {
		t.Fatalf("annotations=%v", annotations)
	}
	native, _ := resource.NativeFromValue(out)
	if native.(map[string]any)["requestedAt"] != stamp {
		t.Fatalf("result=%v stamp=%s", native, stamp)
	}
}

func TestResumeClearsSuspendAndRequestsReconcile(t *testing.T) {
	c, fake := fakeClient(t, object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "apps", "web", map[string]any{"suspend": true}, readyStatus("True")))
	if _, err := runInstanceAction(context.Background(), c, "Kustomization", actionRequest(t, "flux::v1::Kustomization", "apps/web", actionResume, map[string]any{})); err != nil {
		t.Fatal(err)
	}
	got := patches(fake)
	if len(got) != 1 || !strings.Contains(got[0], `"spec":{"suspend":false}`) || !strings.Contains(got[0], reconcileAnnotation) {
		t.Fatalf("patches=%v", got)
	}
}

func TestReconcileWithSourceAnnotatesTheSourceFirst(t *testing.T) {
	source := object("source.toolkit.fluxcd.io/v1", "GitRepository", "apps", "src", map[string]any{}, nil)
	parent := object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "apps", "web", map[string]any{"sourceRef": map[string]any{"kind": "GitRepository", "name": "src"}}, nil)
	c, fake := fakeClient(t, source, parent)
	// The controllers answer the request they are given: the source first, as the wait on it requires.
	answer := func(kind, ns, name string) {
		o := mustGet(t, c, kind, ns, name)
		stamp := o["metadata"].(map[string]any)["annotations"].(map[string]any)[reconcileAnnotation].(string)
		o["status"] = map[string]any{"lastHandledReconcileAt": stamp, "observedGeneration": int64(1), "conditions": []any{map[string]any{"type": "Ready", "status": "True"}}}
		gvr, _ := c.gvrOf(kind)
		if _, err := fake.Resource(gvr).Namespace(ns).Update(context.Background(), &unstructured.Unstructured{Object: o}, metaUpdate); err != nil {
			t.Error(err)
		}
	}
	done := make(chan error, 1)
	go func() {
		_, err := runInstanceAction(context.Background(), c, "Kustomization", actionRequest(t, "flux::v1::Kustomization", "apps/web", actionReconcileWithSource, map[string]any{}))
		done <- err
	}()
	waitFor(t, func() bool { return len(patches(fake)) == 1 })
	if !strings.HasPrefix(patches(fake)[0], "gitrepositories/src ") {
		t.Fatalf("patches=%v", patches(fake))
	}
	answer("GitRepository", "apps", "src")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got := patches(fake)
	if len(got) != 2 || !strings.HasPrefix(got[1], "kustomizations/web ") {
		t.Fatalf("patches=%v", got)
	}
}

func TestReconcileRefusesSuspendedObject(t *testing.T) {
	c, fake := fakeClient(t, object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "apps", "web", map[string]any{"suspend": true}, nil))
	_, err := runInstanceAction(context.Background(), c, "Kustomization", actionRequest(t, "flux::v1::Kustomization", "apps/web", actionReconcile, map[string]any{}))
	if resource.ErrorCode(err) != "INVALID_REQUEST" || len(patches(fake)) != 0 {
		t.Fatalf("err=%v patches=%v", err, patches(fake))
	}
}

func TestReconcileSkipsStaticOCISourceAndRejectsSuspendedSource(t *testing.T) {
	chart := object("source.toolkit.fluxcd.io/v1", "HelmChart", "apps", "chart", map[string]any{"sourceRef": map[string]any{"kind": "HelmRepository", "name": "repo"}}, nil)
	repo := object("source.toolkit.fluxcd.io/v1", "HelmRepository", "apps", "repo", map[string]any{"type": "oci"}, nil)
	c, fake := fakeClient(t, chart, repo)
	if _, err := runInstanceAction(context.Background(), c, "HelmChart", actionRequest(t, "flux::v1::HelmChart", "apps/chart", actionReconcileWithSource, map[string]any{})); err != nil {
		t.Fatal(err)
	}
	if got := patches(fake); len(got) != 1 || !strings.HasPrefix(got[0], "helmcharts/chart ") {
		t.Fatalf("patches=%v", got)
	}

	chart2 := object("source.toolkit.fluxcd.io/v1", "HelmChart", "apps", "chart", map[string]any{"sourceRef": map[string]any{"kind": "HelmRepository", "name": "repo"}}, nil)
	repo2 := object("source.toolkit.fluxcd.io/v1", "HelmRepository", "apps", "repo", map[string]any{"suspend": true}, nil)
	c, fake = fakeClient(t, chart2, repo2)
	_, err := runInstanceAction(context.Background(), c, "HelmChart", actionRequest(t, "flux::v1::HelmChart", "apps/chart", actionReconcileWithSource, map[string]any{}))
	if err == nil || len(patches(fake)) != 0 {
		t.Fatalf("err=%v patches=%v", err, patches(fake))
	}
}

func TestReconcileRejectsASourceCycle(t *testing.T) {
	c, fake := fakeClient(t)
	_, err := c.reconcileGraph(context.Background(), objectKey{"Kustomization", "ns", "app"}, "stamp", false, true, map[objectKey]bool{{"kustomization", "ns", "app"}: true})
	if err == nil || len(fake.Actions()) != 0 {
		t.Fatalf("cycle dispatched: %v, %v", err, fake.Actions())
	}
}

func TestWaitTerminalFailureIsAnError(t *testing.T) {
	o := object("source.toolkit.fluxcd.io/v1", "GitRepository", "apps", "src", map[string]any{}, map[string]any{
		"lastHandledReconcileAt": "stamp", "observedGeneration": int64(1),
		"conditions": []any{map[string]any{"type": "Ready", "status": "False", "message": "clone failed"}},
	})
	c, _ := fakeClient(t, o)
	k, _ := kindByName("GitRepository")
	_, err := c.waitReady(context.Background(), k, "apps", "src", "stamp")
	var op *resource.ResourceOperationError
	if !asOperation(err, &op) || op.Message != "GitRepository apps/src did not become ready. clone failed" {
		t.Fatalf("err=%v", err)
	}
}

func TestWaitStopsOnCancellationBeforeReading(t *testing.T) {
	c, fake := fakeClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	k, _ := kindByName("GitRepository")
	if _, err := c.waitReady(ctx, k, "apps", "src", "now"); err == nil || len(fake.Actions()) != 0 {
		t.Fatalf("err=%v actions=%v", err, fake.Actions())
	}
}

func TestBadParametersAreFieldErrors(t *testing.T) {
	c, _ := fakeClient(t)
	_, err := runInstanceAction(context.Background(), c, "Kustomization", actionRequest(t, "flux::v1::Kustomization", "apps/web", actionReconcile, map[string]any{"timeout_seconds": int64(500)}))
	var op *resource.ResourceOperationError
	if !asOperation(err, &op) || op.Code != "INVALID_INPUT" || op.Fields["/timeout_seconds"] == "" {
		t.Fatalf("err=%#v", err)
	}
}

func TestWaitDeadlineIsATimeout(t *testing.T) {
	c, fake := fakeClient(t)
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	k, _ := kindByName("GitRepository")
	_, err := c.waitReady(ctx, k, "apps", "src", "now")
	if resource.ErrorCode(err) != "TIMEOUT" || len(fake.Actions()) != 0 {
		t.Fatalf("err=%v actions=%v", err, fake.Actions())
	}
}

func TestAWaitThatNeverEndsIsATimeout(t *testing.T) {
	// The source is never handled by a controller, so the wait for it ends at the deadline, and says TIMEOUT on the wire.
	source := object("source.toolkit.fluxcd.io/v1", "GitRepository", "apps", "src", map[string]any{}, nil)
	parent := object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "apps", "web", map[string]any{"sourceRef": map[string]any{"kind": "GitRepository", "name": "src"}}, nil)
	c, _ := fakeClient(t, source, parent)
	// No wait_for_ready: the wait for the source is bounded all the same.
	_, err := runInstanceAction(context.Background(), c, "Kustomization", actionRequest(t, "flux::v1::Kustomization", "apps/web", actionReconcileWithSource, map[string]any{"timeout_seconds": int64(1)}))
	var op *resource.ResourceOperationError
	mapped := classifier{}.ClassifyError(err)
	if !asOperation(mapped, &op) || op.Code != "TIMEOUT" {
		t.Fatalf("err=%v mapped=%v", err, mapped)
	}
}

func TestActionsRefuseAReplacedObject(t *testing.T) {
	c, fake := fakeClient(t, kustomization("one", "5", "uid-new", false))
	for _, action := range []string{actionSuspend, actionResume, actionReconcile} {
		req := actionRequest(t, "flux::v1::Kustomization", "apps/one", action, map[string]any{})
		req.Reference.Incarnation = new("uid-old")
		if _, err := runInstanceAction(context.Background(), c, "Kustomization", req); resource.ErrorCode(err) != "NOT_FOUND" {
			t.Errorf("%s: err=%v", action, err)
		}
	}
	if got := patches(fake); len(got) != 0 {
		t.Fatalf("patches=%v", got)
	}
}

func TestReconcileWithSourceNamesAMissingSource(t *testing.T) {
	c, _ := fakeClient(t, object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "apps", "web", map[string]any{"sourceRef": map[string]any{"kind": "GitRepository", "name": "gone"}}, nil))
	_, err := runInstanceAction(context.Background(), c, "Kustomization", actionRequest(t, "flux::v1::Kustomization", "apps/web", actionReconcileWithSource, map[string]any{}))
	var op *resource.ResourceOperationError
	if !asOperation(err, &op) || op.Code != "NOT_FOUND" || op.Message != "The source GitRepository apps/gone does not exist in this cluster." {
		t.Fatalf("err=%v", err)
	}
}
