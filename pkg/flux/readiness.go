package flux

import (
	"context"
	"time"

	resource "github.com/omniviewdev/plugin-sdk/pkg/resource/v2"
)

func objectMap(value any) map[string]any { result, _ := value.(map[string]any); return result }
func stringField(value map[string]any, key string) string {
	result, _ := value[key].(string)
	return result
}

func currentGeneration(meta, status, ready map[string]any) bool {
	generation, ok := meta["generation"].(int64)
	if !ok {
		return false
	}
	observed := status["observedGeneration"]
	if observed == nil {
		observed = ready["observedGeneration"]
	}
	value, ok := observed.(int64)
	return ok && value == generation
}

// readyObservation fences all conditions by the requested reconcile timestamp
// and observed generation before interpreting either success or failure.
func readyObservation(object map[string]any, requested string) (bool, bool) {
	meta, status := objectMap(object["metadata"]), objectMap(object["status"])
	if meta["deletionTimestamp"] != nil {
		return false, true
	}
	if suspended, _ := objectMap(object["spec"])["suspend"].(bool); suspended {
		return false, true
	}
	if stringField(status, "lastHandledReconcileAt") != requested {
		return false, false
	}

	conditions, _ := status["conditions"].([]any)
	var ready, stalled map[string]any
	for _, item := range conditions {
		condition := objectMap(item)
		switch stringField(condition, "type") {
		case "Ready":
			ready = condition
		case "Stalled":
			stalled = condition
		}
	}
	if !currentGeneration(meta, status, ready) {
		return false, false
	}
	if stringField(stalled, "status") == "True" || stringField(ready, "status") == "False" {
		return false, true
	}
	return stringField(ready, "status") == "True", false
}

// waitReady polls the object until the controller has handled the requested reconcile and says whether it is ready.
func (c *fluxClient) waitReady(ctx context.Context, kind kindDef, namespace, name, requested string) (map[string]any, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		object, err := c.get(ctx, kind, namespace, name)
		if err != nil {
			return nil, err
		}
		ready, terminal := readyObservation(object, requested)
		if ready {
			return object, nil
		}
		if terminal {
			return nil, resource.NewError("PROVIDER_ERROR", "Reconciliation did not become ready.")
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}
