package flux

import (
	"context"
	"strings"

	resource "github.com/omniviewdev/plugin-sdk/pkg/resource/v2"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

type objectKey struct{ Kind, Namespace, Name string }

// sourceOf follows Flux controller references without consulting unrelated
// objects such as Secrets or ConfigMaps.
func sourceOf(key objectKey, object map[string]any) (objectKey, bool, error) {
	spec := objectMap(object["spec"])
	var ref map[string]any
	switch strings.ToLower(key.Kind) {
	case "kustomization", "helmchart":
		ref = objectMap(spec["sourceRef"])
	case "helmrelease":
		ref = objectMap(spec["chartRef"])
		if ref == nil {
			chart := objectMap(spec["chart"])
			if chart == nil {
				return objectKey{}, false, unsupported()
			}
			kind := stringField(chart, "kind")
			if kind == "" {
				kind = "HelmChart"
			}
			namespace := key.Namespace
			if strings.EqualFold(kind, "HelmChart") {
				if ns := stringField(objectMap(objectMap(chart["spec"])["sourceRef"]), "namespace"); ns != "" {
					namespace = ns
				}
			}
			if !strings.EqualFold(kind, "HelmChart") && !strings.EqualFold(kind, "OCIRepository") {
				return objectKey{}, false, unsupported()
			}
			return objectKey{kind, namespace, key.Namespace + "-" + key.Name}, true, nil
		}
	default:
		return objectKey{}, false, nil
	}
	if ref == nil {
		return objectKey{}, false, unsupported()
	}
	kind, name := stringField(ref, "kind"), stringField(ref, "name")
	if strings.EqualFold(key.Kind, "HelmRelease") && kind == "" {
		kind = "HelmChart"
	}
	allowed := false
	switch strings.ToLower(key.Kind) {
	case "kustomization":
		allowed = strings.EqualFold(kind, "GitRepository") || strings.EqualFold(kind, "OCIRepository") || strings.EqualFold(kind, "Bucket")
	case "helmrelease":
		allowed = strings.EqualFold(kind, "HelmChart") || strings.EqualFold(kind, "OCIRepository")
	case "helmchart":
		allowed = strings.EqualFold(kind, "HelmRepository") || strings.EqualFold(kind, "GitRepository") || strings.EqualFold(kind, "Bucket")
	}
	if !allowed || name == "" {
		return objectKey{}, false, unsupported()
	}
	namespace := key.Namespace
	if !strings.EqualFold(key.Kind, "HelmChart") {
		if ns := stringField(ref, "namespace"); ns != "" {
			namespace = ns
		}
	}
	return objectKey{kind, namespace, name}, true, nil
}

func staticObject(key objectKey, object map[string]any) bool {
	return strings.EqualFold(key.Kind, "Alert") || strings.EqualFold(key.Kind, "Provider") || (strings.EqualFold(key.Kind, "HelmRepository") && strings.EqualFold(stringField(objectMap(object["spec"]), "type"), "oci"))
}

func unsupported() error { return resource.NewError("UNSUPPORTED", "The operation is not supported.") }

// reconcileGraph annotates the object, and with withSource first the source it reads, so that the controller acts at
// once. With wait it returns when the controller has handled the request.
func (c *fluxClient) reconcileGraph(ctx context.Context, key objectKey, timestamp string, wait, withSource bool, visited map[objectKey]bool) (map[string]any, error) {
	canonical := objectKey{strings.ToLower(key.Kind), key.Namespace, key.Name}
	if visited[canonical] {
		return nil, resource.NewError("INVALID_REQUEST", "The sources of "+key.Kind+" "+key.Name+" refer to each other.")
	}
	visited[canonical] = true
	kind, ok := kindByName(key.Kind)
	if !ok || !kind.Reconcilable {
		return nil, resource.NewError("UNSUPPORTED", key.Kind+" has no controller to reconcile it.")
	}
	body, err := c.get(ctx, kind, key.Namespace, key.Name)
	if err != nil {
		return nil, err
	}
	if suspended, _ := objectMap(body["spec"])["suspend"].(bool); suspended {
		return nil, resource.NewError("INVALID_REQUEST", key.Kind+" "+key.Name+" is suspended.")
	}
	if staticObject(key, body) {
		return nil, resource.NewError("INVALID_REQUEST", key.Kind+" "+key.Name+" has no controller to reconcile it.")
	}
	if withSource {
		child, ok, err := sourceOf(key, body)
		if err != nil {
			return nil, err
		}
		if ok {
			childKind, found := kindByName(child.Kind)
			if !found {
				return nil, unsupported()
			}
			childBody, err := c.get(ctx, childKind, child.Namespace, child.Name)
			if apierrors.IsNotFound(err) {
				return nil, resource.NewError("NOT_FOUND", "The source "+child.Kind+" "+child.Namespace+"/"+child.Name+" does not exist in this cluster.")
			}
			if err != nil {
				return nil, err
			}
			if suspended, _ := objectMap(childBody["spec"])["suspend"].(bool); suspended {
				return nil, resource.NewError("INVALID_REQUEST", "The source "+child.Kind+" "+child.Name+" is suspended.")
			}
			if !staticObject(child, childBody) {
				if _, err := c.reconcileGraph(ctx, child, timestamp, true, true, visited); err != nil {
					return nil, err
				}
			}
		}
	}
	stored, err := c.patchObject(ctx, kind, key.Namespace, key.Name, map[string]any{
		"metadata": map[string]any{"annotations": map[string]any{reconcileAnnotation: timestamp}},
	})
	if err != nil {
		return nil, err
	}
	if wait {
		return c.waitReady(ctx, kind, key.Namespace, key.Name, timestamp)
	}
	return stored, nil
}
