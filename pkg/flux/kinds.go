package flux

import (
	"strings"

	logging "github.com/omniviewdev/plugin-sdk/log"
)

func fluxLog() logging.Logger { return logging.Default().Named("flux") }

const (
	providerID       = "flux"
	representationID = "native"
	representationV  = "1"

	// typeController is the one type that is no Flux custom resource: the Deployments that run Flux.
	typeController = "flux::v1::Controller"
	kindController = "Controller"

	controllerNamespace = "flux-system"

	reconcileAnnotation = "reconcile.fluxcd.io/requestedAt"
)

// kindDef describes one Flux custom resource kind.
type kindDef struct {
	// Kind is the Kubernetes kind, which is also the key in the type id: flux::v1::<Kind>.
	Kind string
	// Plural is the display name of the list.
	Plural string
	// Group is the API group of the kind.
	Group string
	// Suspendable kinds honour spec.suspend.
	Suspendable bool
	// WithSource kinds can be reconciled together with the source they read.
	WithSource bool
	// Reconcilable kinds have a controller that acts on the reconcile annotation.
	Reconcilable bool
}

func (k kindDef) typeID() string { return "flux::v1::" + k.Kind }

const (
	groupKustomize    = "kustomize.toolkit.fluxcd.io"
	groupHelm         = "helm.toolkit.fluxcd.io"
	groupSource       = "source.toolkit.fluxcd.io"
	groupNotification = "notification.toolkit.fluxcd.io"
	groupImage        = "image.toolkit.fluxcd.io"
)

// fluxGroups are the API groups discovery reads.
var fluxGroups = []string{groupKustomize, groupHelm, groupSource, groupNotification, groupImage}

// fluxKinds are the 13 kinds the plugin serves, in the order the UI lists them.
var fluxKinds = []kindDef{
	{Kind: "Kustomization", Plural: "Kustomizations", Group: groupKustomize, Suspendable: true, WithSource: true, Reconcilable: true},
	{Kind: "HelmRelease", Plural: "HelmReleases", Group: groupHelm, Suspendable: true, WithSource: true, Reconcilable: true},
	{Kind: "GitRepository", Plural: "GitRepositories", Group: groupSource, Suspendable: true, Reconcilable: true},
	{Kind: "OCIRepository", Plural: "OCIRepositories", Group: groupSource, Suspendable: true, Reconcilable: true},
	{Kind: "HelmRepository", Plural: "HelmRepositories", Group: groupSource, Suspendable: true, Reconcilable: true},
	{Kind: "HelmChart", Plural: "HelmCharts", Group: groupSource, Suspendable: true, WithSource: true, Reconcilable: true},
	{Kind: "Bucket", Plural: "Buckets", Group: groupSource, Suspendable: true, Reconcilable: true},
	{Kind: "Alert", Plural: "Alerts", Group: groupNotification},
	{Kind: "Provider", Plural: "Providers", Group: groupNotification},
	{Kind: "Receiver", Plural: "Receivers", Group: groupNotification, Suspendable: true, Reconcilable: true},
	{Kind: "ImageRepository", Plural: "ImageRepositories", Group: groupImage, Suspendable: true, Reconcilable: true},
	{Kind: "ImagePolicy", Plural: "ImagePolicies", Group: groupImage, Reconcilable: true},
	{Kind: "ImageUpdateAutomation", Plural: "ImageUpdateAutomations", Group: groupImage, Suspendable: true, Reconcilable: true},
}

func kindByType(typ string) (kindDef, bool) {
	for _, k := range fluxKinds {
		if k.typeID() == typ {
			return k, true
		}
	}
	return kindDef{}, false
}

func kindByName(name string) (kindDef, bool) {
	for _, k := range fluxKinds {
		if strings.EqualFold(k.Kind, name) {
			return k, true
		}
	}
	return kindDef{}, false
}

// State words of the omniview body member, as the UI's STATE_LABEL keys.
const (
	stateReady       = "ready"
	stateFailed      = "failed"
	stateStalled     = "stalled"
	stateReconciling = "reconciling"
	stateSuspended   = "suspended"
	stateUnknown     = "unknown"
)

func conditionsOf(object map[string]any) []map[string]any {
	items, _ := objectMap(object["status"])["conditions"].([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if c := objectMap(item); c != nil {
			out = append(out, c)
		}
	}
	return out
}

func hasCondition(conditions []map[string]any, typ, status string) bool {
	for _, c := range conditions {
		if stringField(c, "type") == typ && stringField(c, "status") == status {
			return true
		}
	}
	return false
}

// isStatic reports an object that no controller reports status for: configuration other objects read, so there is
// nothing to be ready or failed. Port of isStatic in the previous UI's flux.ts.
func isStatic(kind string, object map[string]any) bool {
	if len(conditionsOf(object)) > 0 {
		return false
	}
	return kind == "Alert" || kind == "Provider" || (kind == "HelmRepository" && stringField(objectMap(object["spec"]), "type") == "oci")
}

// fluxState is the one word that says how an object stands. Port of fluxState in the previous UI's flux.ts.
func fluxState(kind string, object map[string]any) string {
	if suspended, _ := objectMap(object["spec"])["suspend"].(bool); suspended {
		return stateSuspended
	}
	if isStatic(kind, object) {
		return stateReady
	}
	conditions := conditionsOf(object)
	switch {
	case hasCondition(conditions, "Stalled", "True"):
		return stateStalled
	case hasCondition(conditions, "Ready", "True"):
		return stateReady
	// A failed object that is being retried reports Reconciling too; it is still failing.
	case hasCondition(conditions, "Ready", "False"):
		return stateFailed
	case hasCondition(conditions, "Reconciling", "True"), hasCondition(conditions, "Ready", "Unknown"):
		return stateReconciling
	}
	return stateUnknown
}

func readyCondition(object map[string]any) map[string]any {
	for _, c := range conditionsOf(object) {
		if stringField(c, "type") == "Ready" {
			return c
		}
	}
	return nil
}

// fluxRevision is the revision Flux last applied or, for a source, last fetched.
func fluxRevision(object map[string]any) string {
	status := objectMap(object["status"])
	if s := stringField(status, "lastAppliedRevision"); s != "" {
		return s
	}
	if s := stringField(objectMap(status["artifact"]), "revision"); s != "" {
		return s
	}
	return stringField(status, "lastAttemptedRevision")
}

// sourceRefOf is the source a Kustomization or HelmRelease pulls from, if it declares one.
func sourceRefOf(object map[string]any) map[string]any {
	spec := objectMap(object["spec"])
	ref := objectMap(spec["sourceRef"])
	if ref == nil {
		ref = objectMap(spec["chartRef"])
	}
	if ref == nil {
		ref = objectMap(objectMap(objectMap(spec["chart"])["spec"])["sourceRef"])
	}
	kind, name := stringField(ref, "kind"), stringField(ref, "name")
	if kind == "" || name == "" {
		return nil
	}
	namespace := stringField(ref, "namespace")
	if namespace == "" {
		namespace = stringField(objectMap(object["metadata"]), "namespace")
	}
	return map[string]any{"kind": kind, "name": name, "namespace": namespace}
}

// withOmniview adds the member that the UI and the agent read, computed here once: the state word, the Ready
// condition's answer and message, the revision and the source.
func withOmniview(kind string, object map[string]any) {
	summary := map[string]any{
		"state":     fluxState(kind, object),
		"ready":     nil,
		"message":   "",
		"revision":  fluxRevision(object),
		"source":    nil,
		"suspended": false,
	}
	if suspended, _ := objectMap(object["spec"])["suspend"].(bool); suspended {
		summary["suspended"] = true
	}
	if ready := readyCondition(object); ready != nil {
		summary["message"] = stringField(ready, "message")
		switch stringField(ready, "status") {
		case "True":
			summary["ready"] = true
		case "False":
			summary["ready"] = false
		}
	}
	if source := sourceRefOf(object); source != nil {
		summary["source"] = source
	}
	object["omniview"] = summary
}

// withControllerOmniview adds the member for a Flux controller Deployment.
func withControllerOmniview(object map[string]any) {
	meta, spec, status := objectMap(object["metadata"]), objectMap(object["spec"]), objectMap(object["status"])
	replicas := int64(1)
	if n, ok := asInt(spec["replicas"]); ok {
		replicas = n
	}
	readyReplicas, _ := asInt(status["readyReplicas"])
	ready := replicas > 0 && readyReplicas >= replicas
	state := stateFailed
	if ready {
		state = stateReady
	}
	image := controllerImage(object)
	object["omniview"] = map[string]any{
		"state":         state,
		"ready":         ready,
		"replicas":      replicas,
		"readyReplicas": readyReplicas,
		"version":       imageTag(image),
		"fluxVersion":   stringField(objectMap(meta["labels"]), "app.kubernetes.io/version"),
	}
}

func asInt(value any) (int64, bool) {
	switch v := value.(type) {
	case int64:
		return v, true
	case int:
		return int64(v), true
	case int32:
		return int64(v), true
	case float64:
		return int64(v), true
	}
	return 0, false
}

func controllerImage(object map[string]any) string {
	containers, _ := objectMap(objectMap(objectMap(object["spec"])["template"])["spec"])["containers"].([]any)
	if len(containers) == 0 {
		return ""
	}
	return stringField(objectMap(containers[0]), "image")
}

// imageTag is the tag of an image reference, without digest: "ghcr.io/fluxcd/source-controller:v1.4.1" is "v1.4.1".
func imageTag(image string) string {
	image, _, _ = strings.Cut(image, "@")
	tail := image[strings.LastIndex(image, "/")+1:]
	_, tag, _ := strings.Cut(tail, ":")
	return tag
}

// controllerNames are the Deployments `flux install` and `flux bootstrap` create, in the order Flux lists them.
var controllerNames = []string{
	"source-controller", "kustomize-controller", "helm-controller",
	"notification-controller", "image-reflector-controller", "image-automation-controller",
}

// isControllerDeployment keeps the Deployments that run Flux: the ones labelled as part of it, and the ones that have
// a Flux controller's name and image.
func isControllerDeployment(object map[string]any) bool {
	meta := objectMap(object["metadata"])
	if stringField(objectMap(meta["labels"]), "app.kubernetes.io/part-of") == "flux" {
		return true
	}
	name := stringField(meta, "name")
	for _, candidate := range controllerNames {
		if name == candidate {
			return strings.Contains(controllerImage(object), "flux")
		}
	}
	return false
}
