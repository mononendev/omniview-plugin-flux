package flux

import "testing"

func TestReadinessRequiresCurrentTimestampAndGeneration(t *testing.T) {
	object := map[string]any{
		"metadata": map[string]any{"generation": int64(2)},
		"status":   map[string]any{"lastHandledReconcileAt": "old", "observedGeneration": int64(1), "conditions": []any{map[string]any{"type": "Ready", "status": "False"}, map[string]any{"type": "Stalled", "status": "True"}}},
	}
	if ready, terminal := readyObservation(object, "new"); ready || terminal {
		t.Fatal("stale failure terminated wait")
	}
	status := objectMap(object["status"])
	status["lastHandledReconcileAt"] = "new"
	if ready, terminal := readyObservation(object, "new"); ready || terminal {
		t.Fatal("stale generation terminated wait")
	}
	status["observedGeneration"] = int64(2)
	if ready, terminal := readyObservation(object, "new"); ready || !terminal {
		t.Fatal("current failure was not terminal")
	}
	status["conditions"] = []any{map[string]any{"type": "Ready", "status": "True"}}
	if ready, terminal := readyObservation(object, "new"); !ready || terminal {
		t.Fatal("current readiness not accepted")
	}
}

func TestReadinessUsesReadyConditionGeneration(t *testing.T) {
	object := map[string]any{"metadata": map[string]any{"generation": int64(3)}, "status": map[string]any{"lastHandledReconcileAt": "now", "conditions": []any{map[string]any{"type": "Ready", "status": "True", "observedGeneration": int64(3)}}}}
	ready, terminal := readyObservation(object, "now")
	if !ready || terminal {
		t.Fatalf("ready=%v terminal=%v", ready, terminal)
	}
	f, include := findingFor("GitRepository", object)
	if include || f.Ready == nil || !*f.Ready {
		t.Fatalf("condition fallback lost: %+v", f)
	}
}

// The source and kustomize controllers leave status.observedGeneration at -1 until a reconcile succeeds, and say in
// the Ready condition which generation has failed.
func TestAFailureBeforeTheFirstSuccessIsTerminal(t *testing.T) {
	object := map[string]any{
		"metadata": map[string]any{"generation": int64(1)},
		"status": map[string]any{"lastHandledReconcileAt": "now", "observedGeneration": int64(-1), "conditions": []any{
			map[string]any{"type": "Reconciling", "status": "True", "observedGeneration": int64(1)},
			map[string]any{"type": "Ready", "status": "False", "observedGeneration": int64(1)},
		}},
	}
	if ready, terminal := readyObservation(object, "now"); ready || !terminal {
		t.Fatalf("ready=%v terminal=%v", ready, terminal)
	}
	if f, include := findingFor("Kustomization", object); !include || f.Ready == nil || *f.Ready {
		t.Fatalf("finding=%+v", f)
	}
}
