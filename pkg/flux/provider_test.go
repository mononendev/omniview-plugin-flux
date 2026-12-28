package flux

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	sdkaction "github.com/omniviewdev/plugin-sdk/pkg/action"
	resource "github.com/omniviewdev/plugin-sdk/pkg/resource/v2"
)

func target(typ string) resource.ReadTarget {
	return resource.ReadTarget{Provider: providerID, Authority: "test", Type: typ, Representation: representationID}
}

func bodyOf(t *testing.T, r resource.Record) map[string]any {
	t.Helper()
	raw, err := resource.NativeFromValue(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return raw.(map[string]any)
}

func TestEnumerateReportsFailedState(t *testing.T) {
	c, _ := fakeClient(t, object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "apps", "web",
		map[string]any{"suspend": false}, map[string]any{"conditions": []any{map[string]any{"type": "Ready", "status": "False"}}}))
	page, err := enumerate(context.Background(), c, "Kustomization", resource.EnumerateRequest{Target: target("flux::v1::Kustomization")})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Records) != 1 || page.Records[0].Reference.Address.ID != "apps/web" {
		t.Fatalf("records=%+v", page.Records)
	}
	summary := bodyOf(t, page.Records[0])["omniview"].(map[string]any)
	if summary["state"] != "failed" || summary["ready"] != false {
		t.Fatalf("omniview=%v", summary)
	}
	if _, has := bodyOf(t, page.Records[0])["metadata"].(map[string]any)["managedFields"]; has {
		t.Fatal("managed fields kept")
	}
}

func TestEnumeratePagesByID(t *testing.T) {
	c, _ := fakeClient(t,
		object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "a", "one", nil, nil),
		object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "a", "two", nil, nil),
		object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", "b", "three", nil, nil))
	var seen []string
	var cursor *string
	for {
		page, err := enumerate(context.Background(), c, "Kustomization", resource.EnumerateRequest{Target: target("flux::v1::Kustomization"), PageSize: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page.Records {
			seen = append(seen, r.Reference.Address.ID)
		}
		if page.NextCursor == nil {
			break
		}
		cursor = page.NextCursor
	}
	if strings.Join(seen, ",") != "a/one,a/two,b/three" {
		t.Fatalf("seen=%v", seen)
	}
}

func TestGetMissingIsNotFound(t *testing.T) {
	c, _ := fakeClient(t)
	_, err := getRecord(context.Background(), c, "Kustomization", resource.GetRequest{Reference: reference(providerID, "x", "flux::v1::Kustomization", "apps/none")})
	if got := resource.ErrorCode(classifier{}.ClassifyError(err)); got != "NOT_FOUND" {
		t.Fatalf("code=%q err=%v", got, err)
	}
}

func TestControllersAreTheFluxDeployments(t *testing.T) {
	flux := object("apps/v1", "Deployment", controllerNamespace, "source-controller", map[string]any{
		"replicas": int64(1),
		"template": map[string]any{"spec": map[string]any{"containers": []any{map[string]any{"image": "ghcr.io/fluxcd/source-controller:v1.4.1"}}}},
	}, map[string]any{"readyReplicas": int64(1)})
	flux.SetLabels(map[string]string{"app.kubernetes.io/part-of": "flux", "app.kubernetes.io/version": "v2.4.0"})
	other := object("apps/v1", "Deployment", controllerNamespace, "web", map[string]any{"replicas": int64(1)}, nil)
	c, _ := fakeClient(t, flux, other)
	entries, _, err := fetch(context.Background(), c, kindController, scopeFilter{}, "")
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries=%d err=%v", len(entries), err)
	}
	var body map[string]any
	_ = json.Unmarshal(entries[0].Raw, &body)
	summary := body["omniview"].(map[string]any)
	if summary["version"] != "v1.4.1" || summary["fluxVersion"] != "v2.4.0" || summary["ready"] != true {
		t.Fatalf("omniview=%v", summary)
	}
}

func TestCatalogListsServedKindsAndNamesUnread(t *testing.T) {
	kustomization, _ := kindByName("Kustomization")
	helm, _ := kindByName("HelmRelease")
	catalog := buildCatalog(catalogFacts{served: []kindDef{kustomization}, unread: []string{helm.Kind}})
	if err := resource.ValidateAuthoredCatalog(catalog); err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, typ := range catalog.Types {
		types = append(types, typ.Type)
	}
	if strings.Join(types, ",") != "flux::v1::Kustomization,"+typeController {
		t.Fatalf("types=%v", types)
	}
	if len(catalog.Unread) != 1 || catalog.Unread[0] != "flux::v1::HelmRelease" {
		t.Fatalf("unread=%v", catalog.Unread)
	}
	other := buildCatalog(catalogFacts{served: []kindDef{kustomization}})
	if other.Revision == catalog.Revision {
		t.Fatal("unread did not change the revision")
	}
}

func TestCatalogOfEveryKindIsValid(t *testing.T) {
	catalog := buildCatalog(catalogFacts{served: fluxKinds})
	if err := resource.ValidateAuthoredCatalog(catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Types) != 14 {
		t.Fatalf("types=%d", len(catalog.Types))
	}
}

func TestActionDescriptorsAreValid(t *testing.T) {
	for _, k := range fluxKinds {
		if descriptors := actionsOf(k); len(descriptors) > 0 {
			if err := sdkaction.ValidateAuthoredCatalog(descriptors); err != nil {
				t.Fatalf("%s: %v", k.Kind, err)
			}
		}
	}
	if err := sdkaction.ValidateAuthoredCatalog(connectionActions().Actions); err != nil {
		t.Fatal(err)
	}
}

func TestActionsMatchWhatEachKindCanDo(t *testing.T) {
	ids := func(name string) string {
		k, _ := kindByName(name)
		var out []string
		for _, d := range actionsOf(k) {
			out = append(out, d.ID)
		}
		return strings.Join(out, ",")
	}
	if got := ids("Kustomization"); got != "reconcile,reconcile-with-source,suspend,resume" {
		t.Fatalf("Kustomization: %s", got)
	}
	if got := ids("GitRepository"); got != "reconcile,suspend,resume" {
		t.Fatalf("GitRepository: %s", got)
	}
	if got := ids("ImagePolicy"); got != "reconcile" {
		t.Fatalf("ImagePolicy: %s", got)
	}
	if got := ids("Alert"); got != "" {
		t.Fatalf("Alert: %s", got)
	}
}

func TestConnectionActionStatusIsAgentPresented(t *testing.T) {
	d := connectionActions().Actions[0]
	if !d.AgentEligible() || d.Effect != sdkaction.EffectRead || d.ID != actionStatus {
		t.Fatalf("descriptor=%+v", d)
	}
}

func TestProviderIsAcceptedByTheController(t *testing.T) {
	if _, err := newProvider(func() ([]string, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
}
