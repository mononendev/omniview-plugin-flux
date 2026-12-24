package flux

import (
	"context"
	"errors"
	"testing"
	"time"

	resource "github.com/omniviewdev/plugin-sdk/pkg/resource/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"
)

var (
	kustomizationGVR = schema.GroupVersionResource{Group: groupKustomize, Version: "v1", Resource: "kustomizations"}
	gitRepositoryGVR = schema.GroupVersionResource{Group: groupSource, Version: "v1", Resource: "gitrepositories"}
	helmChartGVR     = schema.GroupVersionResource{Group: groupSource, Version: "v1", Resource: "helmcharts"}
	helmRepoGVR      = schema.GroupVersionResource{Group: groupSource, Version: "v1", Resource: "helmrepositories"}
)

// object makes an unstructured Flux object.
func object(apiVersion, kind, namespace, name string, spec, status map[string]any) *unstructured.Unstructured {
	o := map[string]any{
		"apiVersion": apiVersion,
		"kind":       kind,
		"metadata":   map[string]any{"namespace": namespace, "name": name, "generation": int64(1)},
	}
	if spec != nil {
		o["spec"] = spec
	}
	if status != nil {
		o["status"] = status
	}
	return &unstructured.Unstructured{Object: o}
}

func readyStatus(status string) map[string]any {
	return map[string]any{
		"observedGeneration": int64(1),
		"conditions":         []any{map[string]any{"type": "Ready", "status": status, "message": "msg"}},
	}
}

// fakeClient serves the three kinds the tests use over a fake dynamic client.
func fakeClient(t *testing.T, objects ...runtime.Object) (*fluxClient, *dynamicfake.FakeDynamicClient) {
	t.Helper()
	fake := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{
		kustomizationGVR: "KustomizationList",
		gitRepositoryGVR: "GitRepositoryList",
		helmChartGVR:     "HelmChartList",
		helmRepoGVR:      "HelmRepositoryList",
		deploymentsGVR:   "DeploymentList",
	}, objects...)
	return &fluxClient{dynamic: fake, served: map[string]schema.GroupVersionResource{
		"Kustomization":  kustomizationGVR,
		"GitRepository":  gitRepositoryGVR,
		"HelmChart":      helmChartGVR,
		"HelmRepository": helmRepoGVR,
	}}, fake
}

// patches are the merge patches the fake received, in order, as "<resource>/<name> <body>".
func patches(fake *dynamicfake.FakeDynamicClient) []string {
	var out []string
	for _, a := range fake.Actions() {
		if p, ok := a.(clienttesting.PatchAction); ok {
			out = append(out, p.GetResource().Resource+"/"+p.GetName()+" "+string(p.GetPatch()))
		}
	}
	return out
}

func mustGet(t *testing.T, c *fluxClient, kind, ns, name string) map[string]any {
	t.Helper()
	k, _ := kindByName(kind)
	o, err := c.get(context.Background(), k, ns, name)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

var metaUpdate = metav1.UpdateOptions{}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	for range 400 {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met")
}

func asOperation(err error, target **resource.ResourceOperationError) bool {
	return errors.As(err, target)
}
