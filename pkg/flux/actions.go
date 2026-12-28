package flux

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	sdkaction "github.com/omniviewdev/plugin-sdk/pkg/action"
	resource "github.com/omniviewdev/plugin-sdk/pkg/resource/v2"
)

// Action ids. The agent reads them as flux_status, flux_reconcile, flux_suspend and flux_resume.
const (
	actionReconcile           = "reconcile"
	actionReconcileWithSource = "reconcile-with-source"
	actionSuspend             = "suspend"
	actionResume              = "resume"
	actionStatus              = "status"

	defaultWaitSeconds = 60
)

func notSuspended() *sdkaction.Availability {
	return &sdkaction.Availability{
		Representation: representationID,
		Reason:         "The object is suspended.",
		When:           []sdkaction.Condition{{Field: []string{"spec", "suspend"}, Op: sdkaction.ConditionNotEquals, Value: &sdkaction.Scalar{Kind: "bool", Bool: true}}},
	}
}

func isSuspended() *sdkaction.Availability {
	return &sdkaction.Availability{
		Representation: representationID,
		Reason:         "The object is not suspended.",
		When:           []sdkaction.Condition{{Field: []string{"spec", "suspend"}, Op: sdkaction.ConditionEquals, Value: &sdkaction.Scalar{Kind: "bool", Bool: true}}},
	}
}

func waitSchema() *sdkaction.Schema {
	return &sdkaction.Schema{
		Properties: map[string]sdkaction.SchemaProperty{
			"wait_for_ready": {Type: sdkaction.SchemaBoolean, Description: "Wait until the controller has handled the request and the object is ready or has failed."},
			"timeout_seconds": {
				Type:        sdkaction.SchemaInteger,
				Description: fmt.Sprintf("Seconds to wait when wait_for_ready is set. %d when omitted.", defaultWaitSeconds),
				Minimum:     sdkaction.Number("1"),
				Maximum:     sdkaction.Number("90"),
			},
		},
		AdditionalProperties: new(false),
	}
}

func agentPresentation() *sdkaction.Presentation {
	return &sdkaction.Presentation{Agent: new(true)}
}

// actionsOf are the instance actions of a kind. Each is presented to agents too.
func actionsOf(k kindDef) []sdkaction.Descriptor {
	var out []sdkaction.Descriptor
	if k.Reconcilable {
		out = append(out, sdkaction.Descriptor{
			ID: actionReconcile, Label: "Reconcile", Icon: "rotate-cw", Scope: sdkaction.ScopeInstance, Effect: sdkaction.EffectWrite,
			Description: "Ask the Flux controller to reconcile this " + k.Kind + " now.",
			Keywords:    []string{"sync", "refresh"},
			Group:       "flux", Order: 10,
			ParamsSchema: waitSchema(), Availability: notSuspended(), Presentation: agentPresentation(),
		})
	}
	if k.WithSource {
		out = append(out, sdkaction.Descriptor{
			ID: actionReconcileWithSource, Label: "Reconcile with source", Icon: "refresh", Scope: sdkaction.ScopeInstance, Effect: sdkaction.EffectWrite,
			Description: "Ask the source of this " + k.Kind + " to fetch first, then reconcile the " + k.Kind + ".",
			Keywords:    []string{"sync", "fetch"},
			Group:       "flux", Order: 20,
			ParamsSchema: waitSchema(), Availability: notSuspended(), Presentation: agentPresentation(),
		})
	}
	if k.Suspendable {
		out = append(out,
			sdkaction.Descriptor{
				ID: actionSuspend, Label: "Suspend", Icon: "pause", Scope: sdkaction.ScopeInstance, Effect: sdkaction.EffectWrite, Idempotent: true,
				Description: "Stop the Flux controller from reconciling this " + k.Kind + " until it is resumed.",
				Group:       "flux", Order: 30,
				ParamsSchema: &sdkaction.Schema{AdditionalProperties: new(false)}, Availability: notSuspended(), Presentation: agentPresentation(),
			},
			sdkaction.Descriptor{
				ID: actionResume, Label: "Resume", Icon: "play", Scope: sdkaction.ScopeInstance, Effect: sdkaction.EffectWrite,
				Description: "Let the Flux controller reconcile this " + k.Kind + " again, and request a reconcile now.",
				Group:       "flux", Order: 40,
				ParamsSchema: waitSchema(), Availability: isSuspended(), Presentation: agentPresentation(),
			},
		)
	}
	return out
}

func connectionActions() *resource.ConnectionActionRegistration[fluxClient] {
	return &resource.ConnectionActionRegistration[fluxClient]{
		Actions: []sdkaction.Descriptor{{
			ID: actionStatus, Label: "Flux status", Icon: "git-branch", Scope: sdkaction.ScopeConnection, Effect: sdkaction.EffectRead, Idempotent: true,
			Description: "Lists the Flux objects that are suspended, stalled, failing or not yet ready on the cluster, with their reason and message.",
			ParamsSchema: &sdkaction.Schema{
				Properties: map[string]sdkaction.SchemaProperty{
					"namespace": {Type: sdkaction.SchemaString, Description: "Only objects of this namespace. All namespaces when omitted."},
					"kinds": {
						Type: sdkaction.SchemaArray, Description: "Only these Flux kinds, such as Kustomization or HelmRelease. Every kind the cluster serves when omitted.",
						Items: &sdkaction.SchemaProperty{Type: sdkaction.SchemaString, MinLength: new(uint64(1))},
					},
				},
				AdditionalProperties: new(false),
			},
			// A palette entry for a read with no target would be a command that shows nothing.
			Presentation: &sdkaction.Presentation{Palette: new(false), Agent: new(true)},
		}},
		Action: runConnectionAction,
	}
}

// actionInput is the parameters the actions take.
type actionInput struct {
	WaitForReady   bool
	TimeoutSeconds int64
	Namespace      string
	Kinds          []string
	KindsGiven     bool
}

func parseInput(input resource.Value) (actionInput, error) {
	in := actionInput{TimeoutSeconds: defaultWaitSeconds}
	if input.Kind == "" || input.Kind == "null" {
		return in, nil
	}
	native, err := resource.NativeFromValue(input)
	if err != nil {
		return in, invalidInput("", "The parameters cannot be read.")
	}
	params, ok := native.(map[string]any)
	if !ok {
		return in, invalidInput("", "The parameters must be an object.")
	}
	for key, value := range params {
		switch key {
		case "wait_for_ready":
			b, ok := value.(bool)
			if !ok {
				return in, invalidInput(key, "Must be true or false.")
			}
			in.WaitForReady = b
		case "timeout_seconds":
			n, ok := asInt(value)
			if !ok || n < 1 || n > 90 {
				return in, invalidInput(key, "Must be a whole number from 1 to 90.")
			}
			in.TimeoutSeconds = n
		case "namespace":
			s, ok := value.(string)
			if !ok {
				return in, invalidInput(key, "Must be text.")
			}
			in.Namespace = s
		case "kinds":
			list, ok := value.([]any)
			if !ok {
				return in, invalidInput(key, "Must be a list of kinds.")
			}
			in.KindsGiven = true
			for _, item := range list {
				s, ok := item.(string)
				if !ok || strings.TrimSpace(s) == "" {
					return in, invalidInput(key, "Each kind must be text.")
				}
				in.Kinds = append(in.Kinds, s)
			}
		default:
			return in, invalidInput(key, "Unknown parameter.")
		}
	}
	return in, nil
}

func invalidInput(field, message string) error {
	e := &resource.ResourceOperationError{Code: "INVALID_INPUT", Title: "Invalid parameters", Message: message}
	if field != "" {
		e.Fields = map[string]string{"/" + field: message}
	}
	return e
}

func jsonValue(v any) (resource.Value, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return resource.Value{}, err
	}
	return resource.JSONToValue(raw)
}

func nowStamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// runInstanceAction serves reconcile, reconcile-with-source, suspend and resume.
func runInstanceAction(ctx context.Context, c *fluxClient, kindName string, req resource.ActionRequest) (resource.Value, error) {
	k, ok := kindByName(kindName)
	if !ok {
		return resource.Value{}, resource.NewError("UNSUPPORTED", "This type has no such action.")
	}
	namespace, name, ok := splitID(req.Reference.Address.ID)
	if !ok {
		return resource.Value{}, resource.NewError("NOT_FOUND", "No "+kindName+" with ID "+req.Reference.Address.ID+" exists in this cluster.")
	}
	in, err := parseInput(req.Input)
	if err != nil {
		return resource.Value{}, err
	}
	// A reference that names an incarnation acts on that one: another object at the address is not it.
	if want := req.Reference.Incarnation; want != nil {
		current, err := c.get(ctx, k, namespace, name)
		if err != nil {
			return resource.Value{}, err
		}
		if stringField(objectMap(current["metadata"]), "uid") != *want {
			return resource.Value{}, resource.NewError("NOT_FOUND", "The object has been replaced since it was read.")
		}
	}
	// Anything that waits is bounded: a wait for ready, and the wait for a source before its object.
	if in.WaitForReady || req.Action == actionReconcileWithSource {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(in.TimeoutSeconds)*time.Second)
		defer cancel()
	}
	var result map[string]any
	switch req.Action {
	case actionReconcile, actionReconcileWithSource:
		if req.Action == actionReconcileWithSource && !k.WithSource {
			return resource.Value{}, resource.NewError("UNSUPPORTED", kindName+" has no source to reconcile.")
		}
		if !k.Reconcilable {
			return resource.Value{}, resource.NewError("UNSUPPORTED", kindName+" has no controller to reconcile it.")
		}
		stamp := nowStamp()
		body, err := c.reconcileGraph(ctx, objectKey{k.Kind, namespace, name}, stamp, in.WaitForReady, req.Action == actionReconcileWithSource, map[objectKey]bool{})
		if err != nil {
			return resource.Value{}, err
		}
		result = map[string]any{"state": stateOf(k.Kind, body, stamp), "requestedAt": stamp}
	case actionSuspend:
		if !k.Suspendable {
			return resource.Value{}, resource.NewError("UNSUPPORTED", kindName+" cannot be suspended.")
		}
		body, err := c.patchObject(ctx, k, namespace, name, map[string]any{"spec": map[string]any{"suspend": true}})
		if err != nil {
			return resource.Value{}, err
		}
		state, _ := findingFor(k.Kind, body)
		result = map[string]any{"state": state}
	case actionResume:
		if !k.Suspendable {
			return resource.Value{}, resource.NewError("UNSUPPORTED", kindName+" cannot be suspended.")
		}
		if in.WaitForReady {
			current, err := c.get(ctx, k, namespace, name)
			if err != nil {
				return resource.Value{}, err
			}
			if staticObject(objectKey{Kind: k.Kind}, current) {
				return resource.Value{}, resource.NewError("INVALID_REQUEST", kindName+" has no status to wait for.")
			}
		}
		stamp := nowStamp()
		body, err := c.patchObject(ctx, k, namespace, name, map[string]any{
			"metadata": map[string]any{"annotations": map[string]any{reconcileAnnotation: stamp}},
			"spec":     map[string]any{"suspend": false},
		})
		if err != nil {
			return resource.Value{}, err
		}
		if in.WaitForReady {
			body, err = c.waitReady(ctx, k, namespace, name, stamp)
			if err != nil {
				return resource.Value{}, err
			}
			result = map[string]any{"state": stateOf(k.Kind, body, stamp), "requestedAt": stamp}
		} else {
			state, _ := findingFor(k.Kind, body)
			result = map[string]any{"state": state}
		}
	default:
		return resource.Value{}, resource.NewError("UNSUPPORTED", "This type has no action "+req.Action+".")
	}
	return jsonValue(result)
}

// stateOf is the finding of an object after a requested reconcile: a Ready from before the request does not count.
func stateOf(kind string, body map[string]any, stamp string) finding {
	state, _ := findingFor(kind, body)
	if ready, _ := readyObservation(body, stamp); !ready && state.Ready != nil && *state.Ready {
		state.Ready = nil
	}
	return state
}

func (c *fluxClient) patchObject(ctx context.Context, k kindDef, namespace, name string, patch map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(patch)
	if err != nil {
		return nil, err
	}
	return c.patch(ctx, k, namespace, name, raw)
}

// runConnectionAction serves status.
func runConnectionAction(ctx context.Context, c *fluxClient, req resource.ActionRequest) (resource.Value, error) {
	if req.Action != actionStatus {
		return resource.Value{}, resource.NewError("UNSUPPORTED", "This connection has no action "+req.Action+".")
	}
	in, err := parseInput(req.Input)
	if err != nil {
		return resource.Value{}, err
	}
	var kinds []string
	if in.KindsGiven {
		kinds = in.Kinds
	}
	result, err := c.status(ctx, in.Namespace, kinds)
	if err != nil {
		return resource.Value{}, err
	}
	return jsonValue(result)
}
