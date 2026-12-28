package flux

import (
	"context"
	"fmt"
	"testing"

	resource "github.com/omniviewdev/plugin-sdk/pkg/resource/v2"
	"k8s.io/apimachinery/pkg/runtime"
)

func TestStaticObjectsWithoutConditionsAreNotFindings(t *testing.T) {
	f, ok := findingFor("HelmRepository", map[string]any{"spec": map[string]any{"type": "oci"}})
	if ok || f.Ready != nil {
		t.Fatal("static object incorrectly reported")
	}
	_, ok = findingFor("HelmRepository", map[string]any{"spec": map[string]any{"type": "oci", "suspend": true}})
	if !ok {
		t.Fatal("suspended static object omitted")
	}
}

func TestStatusRejectsStaleReady(t *testing.T) {
	body := map[string]any{"metadata": map[string]any{"generation": int64(2)}, "status": map[string]any{"observedGeneration": int64(1), "conditions": []any{map[string]any{"type": "Ready", "status": "True"}}}}
	f, include := findingFor("GitRepository", body)
	if !include || f.Ready != nil {
		t.Fatalf("stale readiness: %+v", f)
	}
}

func TestStatusListsOnlyWhatNeedsAttention(t *testing.T) {
	c, _ := fakeClient(t,
		object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "apps", "good", map[string]any{}, readyStatus("True")),
		object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "apps", "bad", map[string]any{}, readyStatus("False")),
		object("source.toolkit.fluxcd.io/v1", "GitRepository", "other", "held", map[string]any{"suspend": true}, readyStatus("True")),
	)
	result, err := c.status(context.Background(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range result.Findings {
		names = append(names, f.Kind+"/"+f.Namespace+"/"+f.Name)
	}
	if fmt.Sprint(names) != "[Kustomization/apps/bad GitRepository/other/held]" {
		t.Fatalf("findings=%v", names)
	}
	scoped, err := c.status(context.Background(), "other", []string{"GitRepository"})
	if err != nil || len(scoped.Findings) != 1 || scoped.Findings[0].Name != "held" {
		t.Fatalf("scoped=%+v err=%v", scoped, err)
	}
}

func TestStatusExplicitKindThatIsNotServedFails(t *testing.T) {
	c, _ := fakeClient(t)
	if _, err := c.status(context.Background(), "", []string{"Bucket"}); resource.ErrorCode(err) != "UNSUPPORTED" {
		t.Fatalf("err=%v", err)
	}
	if _, err := c.status(context.Background(), "", []string{"Pod"}); resource.ErrorCode(err) != "INVALID_INPUT" {
		t.Fatalf("err=%v", err)
	}
}

func TestStatusSaysWhenKindsWereUnread(t *testing.T) {
	c, _ := fakeClient(t)
	c.unread = []string{"HelmRelease"}
	result, err := c.status(context.Background(), "", nil)
	if err != nil || result.CatalogCoverage.Kind != "partial" {
		t.Fatalf("coverage=%+v err=%v", result.CatalogCoverage, err)
	}
}

func TestStatusFindingBound(t *testing.T) {
	var objects []runtime.Object
	for i := range 600 {
		objects = append(objects, object("source.toolkit.fluxcd.io/v1", "GitRepository", "apps", fmt.Sprintf("r%03d", i), map[string]any{}, readyStatus("False")))
	}
	c, _ := fakeClient(t, objects...)
	result, err := c.status(context.Background(), "", []string{"GitRepository"})
	if err != nil || len(result.Findings) != statusMaxFindings || !result.Truncated || result.Coverage[0].Stopped != "overall limit" {
		t.Fatalf("findings=%d truncated=%v err=%v", len(result.Findings), result.Truncated, err)
	}
}
