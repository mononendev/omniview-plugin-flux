package flux

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/mononendev/omniview-plugin-flux/pkg/connid"
	sdktypes "github.com/omniviewdev/plugin-sdk/pkg/types"
	sdkutils "github.com/omniviewdev/plugin-sdk/pkg/utils"
)

// fluxClient reaches one cluster. The controller creates it when a connection starts.
type fluxClient struct {
	dynamic   dynamic.Interface
	discovery discovery.DiscoveryInterface

	mu sync.RWMutex
	// served maps a Flux kind to the resource the cluster serves for it; set once, by discover.
	served map[string]schema.GroupVersionResource
	// unread lists the kinds whose API group did not answer.
	unread []string
}

// discoveryTimeout bounds each discovery call, so a server that does not answer cannot hold a connection start.
const discoveryTimeout = 15 * time.Second

var deploymentsGVR = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}

// createClient builds the client of one connection from the context its data names.
func createClient(connection sdktypes.Connection) (*fluxClient, error) {
	contextName, err := connid.ContextFromData(connection.Data)
	if err != nil {
		return nil, err
	}
	path, _ := connection.Data["kubeconfig"].(string)
	if path == "" {
		return nil, errors.New("the connection names no kubeconfig file")
	}
	path, err = sdkutils.ExpandTilde(path)
	if err != nil {
		return nil, err
	}
	rules := &clientcmd.ClientConfigLoadingRules{ExplicitPath: path}
	restConfig, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{CurrentContext: contextName}).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("read kubeconfig context: %w", err)
	}
	dyn, err := dynamic.NewForConfig(restConfig)
	if err != nil {
		return nil, err
	}
	// The timeout belongs to the discovery client alone: on the dynamic client it would end every watch.
	discoveryConfig := rest.CopyConfig(restConfig)
	discoveryConfig.Timeout = discoveryTimeout
	disc, err := discovery.NewDiscoveryClientForConfig(discoveryConfig)
	if err != nil {
		return nil, err
	}
	return &fluxClient{dynamic: dyn, discovery: disc}, nil
}

// discover reads which Flux kinds the cluster serves. A group that is absent is not installed. Each kind is read at
// the preferred version of its group, or at another one when the preferred version lacks it: older Flux releases serve
// some kinds only at a beta version. A version that fails to answer leaves the kinds that no other one has unread.
func (c *fluxClient) discover(ctx context.Context) error {
	disc := discovery.ToDiscoveryInterfaceWithContext(c.discovery)
	groups, err := disc.ServerGroupsWithContext(ctx)
	if err != nil {
		return fmt.Errorf("discover API groups: %w", err)
	}
	versions := map[string][]string{}
	for _, group := range groups.Groups {
		found := []string{group.PreferredVersion.GroupVersion}
		for _, version := range group.Versions {
			if version.GroupVersion != group.PreferredVersion.GroupVersion {
				found = append(found, version.GroupVersion)
			}
		}
		versions[group.Name] = found
	}
	served := map[string]schema.GroupVersionResource{}
	var unread []string
	for _, group := range fluxGroups {
		// missing are the kinds of the group that no version read so far has.
		var missing []string
		for _, k := range fluxKinds {
			if k.Group == group {
				missing = append(missing, k.Kind)
			}
		}
		failed := false
		for _, groupVersion := range versions[group] {
			if len(missing) == 0 {
				break
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			list, err := disc.ServerResourcesForGroupVersionWithContext(ctx, groupVersion)
			if err != nil {
				failed = true
				continue
			}
			gv, _ := schema.ParseGroupVersion(groupVersion)
			for _, resourceInfo := range list.APIResources {
				if !resourceInfo.Namespaced || strings.Contains(resourceInfo.Name, "/") {
					continue
				}
				if at := slices.Index(missing, resourceInfo.Kind); at >= 0 {
					served[resourceInfo.Kind] = gv.WithResource(resourceInfo.Name)
					missing = slices.Delete(missing, at, at+1)
				}
			}
		}
		if failed {
			unread = append(unread, missing...)
		}
	}
	sort.Strings(unread)
	c.mu.Lock()
	c.served, c.unread = served, unread
	c.mu.Unlock()
	return nil
}

// gvrOf is the resource that serves the kind, and whether the cluster serves it.
func (c *fluxClient) gvrOf(kind string) (schema.GroupVersionResource, bool) {
	if kind == kindController {
		return deploymentsGVR, true
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	gvr, ok := c.served[kind]
	return gvr, ok
}

func (c *fluxClient) servedKinds() []kindDef {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]kindDef, 0, len(c.served))
	for _, k := range fluxKinds {
		if _, ok := c.served[k.Kind]; ok {
			out = append(out, k)
		}
	}
	return out
}

func (c *fluxClient) unreadKinds() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return append([]string(nil), c.unread...)
}

func (c *fluxClient) resourceFor(kind, namespace string) (dynamic.ResourceInterface, error) {
	gvr, ok := c.gvrOf(kind)
	if !ok {
		return nil, resourceNotServed(kind)
	}
	if namespace == "" {
		return c.dynamic.Resource(gvr), nil
	}
	return c.dynamic.Resource(gvr).Namespace(namespace), nil
}

func (c *fluxClient) get(ctx context.Context, kind kindDef, namespace, name string) (map[string]any, error) {
	resourceClient, err := c.resourceFor(kind.Kind, namespace)
	if err != nil {
		return nil, err
	}
	object, err := resourceClient.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return object.Object, nil
}

// listAll reads every object of the kind in the namespace (all when empty) matching the field selector, page by page,
// and the resourceVersion the list was taken at, which a watch continues from.
func (c *fluxClient) listAll(ctx context.Context, kind, namespace, fieldSelector string) ([]map[string]any, string, error) {
	resourceClient, err := c.resourceFor(kind, namespace)
	if err != nil {
		return nil, "", err
	}
	var out []map[string]any
	options := metav1.ListOptions{Limit: 500, FieldSelector: fieldSelector}
	version := ""
	for {
		page, err := resourceClient.List(ctx, options)
		if err != nil {
			return nil, "", err
		}
		if version == "" {
			version = page.GetResourceVersion()
		}
		for i := range page.Items {
			out = append(out, page.Items[i].Object)
		}
		if page.GetContinue() == "" {
			return out, version, nil
		}
		options.Continue = page.GetContinue()
	}
}

// patch applies a JSON merge patch and returns the object as it is stored.
func (c *fluxClient) patch(ctx context.Context, kind kindDef, namespace, name string, patch []byte) (map[string]any, error) {
	resourceClient, err := c.resourceFor(kind.Kind, namespace)
	if err != nil {
		return nil, err
	}
	object, err := resourceClient.Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return nil, err
	}
	return object.Object, nil
}

func resourceNotServed(kind string) error {
	return &errNotServed{kind: kind}
}

type errNotServed struct{ kind string }

func (e *errNotServed) Error() string { return "the cluster does not serve " + e.kind }
