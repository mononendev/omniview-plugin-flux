// Package flux serves Flux CD's custom resources, and the Deployments that run Flux, from the clusters of the
// kubeconfig files the person lists.
package flux

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	sdkaction "github.com/omniviewdev/plugin-sdk/pkg/action"
	resource "github.com/omniviewdev/plugin-sdk/pkg/resource/v2"
	"github.com/omniviewdev/plugin-sdk/pkg/sdk"
	"github.com/omniviewdev/plugin-sdk/pkg/types"
	"github.com/omniviewdev/plugin-sdk/settings"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

const pollInterval = 5 * time.Second

// Settings is the plugin's settings: the list of kubeconfig files.
func Settings() []settings.Setting {
	return []settings.Setting{{
		ID:          SettingKubeconfigs,
		Label:       "Kubeconfig files",
		Description: "Kubeconfig files to read clusters from. Contexts in each file become connections.",
		Type:        settings.Text,
		Default:     []string{"~/.kube/config"},
		Display:     settings.DisplayList,
		Keywords:    []string{"kubeconfig", "contexts", "clusters"},
		// A change re-runs connection discovery: new contexts appear and removed ones go, with no restart.
		Effects: []settings.Effect{settings.EffectConnectionDiscovery},
		FileSelection: &settings.SettingFileSelection{
			Enabled:      true,
			AllowFolders: false,
			Multiple:     true,
			DefaultPath:  "~/.kube",
		},
	}}
}

// Register adds the resource capability to plugin.
func Register(plugin *sdk.Plugin) error {
	p, err := newProvider(func() ([]string, error) { return plugin.SettingsProvider.GetStringSlice(SettingKubeconfigs) })
	if err != nil {
		return err
	}
	sdk.RegisterResourcePlugin(plugin, p)
	return nil
}

// provider is the resource controller with the schema answer and features Flux adds.
type provider struct {
	*resource.Controller[fluxClient]
	state *catalogState
}

var (
	_ resource.SchemaResolver    = (*provider)(nil)
	_ resource.FeatureNegotiator = (*provider)(nil)
)

// catalogState remembers, for each started connection, what discovery found.
type catalogState struct {
	mu           sync.RWMutex
	byConnection map[string]catalogFacts
}

type catalogFacts struct {
	served []kindDef
	unread []string
}

func (s *catalogState) set(connection string, facts catalogFacts) {
	s.mu.Lock()
	s.byConnection[connection] = facts
	s.mu.Unlock()
}

func (s *catalogState) forget(connection string) {
	s.mu.Lock()
	delete(s.byConnection, connection)
	s.mu.Unlock()
}

func (s *catalogState) get(connection string) (catalogFacts, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	facts, ok := s.byConnection[connection]
	return facts, ok
}

func newProvider(kubeconfigs func() ([]string, error)) (*provider, error) {
	state := &catalogState{byConnection: map[string]catalogFacts{}}
	registrations := make([]resource.Registration[fluxClient], 0, len(fluxKinds)+1)
	for _, k := range fluxKinds {
		registrations = append(registrations, kindRegistration(k.Kind, k.typeID(), actionsOf(k)))
	}
	registrations = append(registrations, kindRegistration(kindController, typeController, nil))
	controller, err := resource.NewController(resource.Config[fluxClient]{
		Catalog:            state.catalog,
		Registrations:      registrations,
		ConnectionActions:  connectionActions(),
		ConnectionMetadata: connectionMetadata,
		ErrorClassifier:    classifier{},
		Lifecycle: &resource.Lifecycle[fluxClient]{
			LoadConnections: func(ctx context.Context) ([]types.Connection, error) {
				paths, err := kubeconfigs()
				if err != nil {
					return nil, err
				}
				return loadConnections(ctx, paths), nil
			},
			CreateClient: func(_ context.Context, connection types.Connection) (*fluxClient, error) {
				return createClient(connection)
			},
			DestroyClient: func(context.Context, *fluxClient) error { return nil },
			OnStart: func(ctx context.Context, connection types.Connection, client *fluxClient) error {
				if err := client.discover(ctx); err != nil {
					return err
				}
				state.set(connection.ID, catalogFacts{served: client.servedKinds(), unread: client.unreadKinds()})
				return nil
			},
			OnStop: func(_ context.Context, connection types.Connection, _ *fluxClient) error {
				state.forget(connection.ID)
				return nil
			},
		},
	})
	if err != nil {
		return nil, err
	}
	return &provider{Controller: controller, state: state}, nil
}

// Features adds the schema answer to the controller's traits.
func (p *provider) Features(ctx context.Context) (resource.FeatureSet, error) {
	features, err := p.Controller.Features(ctx)
	if err != nil {
		return features, err
	}
	features.Traits = append(features.Traits, resource.FeatureSchemaResolver)
	return features, nil
}

// ResolveSchema states that Flux bodies have no schema of their own, for the exact current binding.
func (p *provider) ResolveSchema(ctx context.Context, request resource.SchemaRequest) (resource.SchemaBinding, error) {
	if err := resource.ValidateSchemaRequest(request); err != nil {
		return resource.SchemaBinding{}, err
	}
	err := p.WithClient(ctx, request.Route, func(ctx context.Context, _ *fluxClient) error {
		catalog, err := p.Catalog(ctx, resource.CatalogRequest{Route: request.Route})
		if err != nil {
			return err
		}
		for _, descriptor := range catalog.Types {
			if descriptor.Type != request.Type {
				continue
			}
			if request.Target.Auxiliary != nil {
				return resource.NewError("UNSUPPORTED", "Flux resources do not provide auxiliary schemas.")
			}
			for _, representation := range descriptor.Representations {
				if request.Target.Representation != nil && representation == *request.Target.Representation {
					return ctx.Err()
				}
			}
			return resource.NewError("RESET_REQUIRED", "The exact schema representation is not current.")
		}
		return resource.NewError("NOT_FOUND", "Resource type is not present in this connection catalog.")
	})
	if err != nil {
		return resource.SchemaBinding{}, err
	}
	return resource.SchemaBinding{State: "absent"}, nil
}

func nativeRepresentation() resource.Representation {
	return resource.Representation{ID: representationID, Revision: representationV}
}

// catalog lists the types the connection's cluster serves, and names as unread the kinds whose API group did not answer.
func (s *catalogState) catalog(ctx context.Context, request resource.CatalogRequest) (resource.Catalog, error) {
	if err := ctx.Err(); err != nil {
		return resource.Catalog{}, err
	}
	facts, started := s.get(request.Route.Connection)
	if !started {
		return resource.Catalog{}, resource.NewError("INVALID_REQUEST", "Connection is not started.")
	}
	return buildCatalog(facts), nil
}

func buildCatalog(facts catalogFacts) resource.Catalog {
	types := make([]resource.ResourceType, 0, len(facts.served)+1)
	names := make([]string, 0, len(facts.served))
	for _, k := range facts.served {
		types = append(types, resourceType(k.typeID(), k.Plural, k.Kind, kindOperations(k)))
		names = append(names, k.Kind)
	}
	types = append(types, resourceType(typeController, "Controllers", kindController, []resource.Operation{resource.OperationGet, resource.OperationEnumerate}))

	unread := make([]string, 0, len(facts.unread))
	for _, kind := range facts.unread {
		if k, ok := kindByName(kind); ok {
			unread = append(unread, k.typeID())
		}
	}
	sort.Strings(unread)
	sum := sha256.Sum256([]byte(strings.Join(names, ",") + "|" + strings.Join(unread, ",")))
	catalog := resource.Catalog{
		Provider: providerID,
		Types:    types,
		Revision: "1-" + hex.EncodeToString(sum[:4]),
		Coverage: resource.Coverage{Kind: "complete"},
	}
	if len(unread) > 0 {
		catalog.Unread = unread
	}
	return catalog
}

func kindOperations(k kindDef) []resource.Operation {
	operations := []resource.Operation{resource.OperationGet, resource.OperationEnumerate}
	if len(actionsOf(k)) > 0 {
		operations = append(operations, resource.OperationAction)
	}
	return operations
}

func resourceType(typ, label, noun string, operations []resource.Operation) resource.ResourceType {
	capabilities := make([]resource.Capability, 0, len(operations)+1)
	for _, op := range operations {
		capabilities = append(capabilities, resource.Capability{Operation: op, Scope: resource.QueryScope{}})
	}
	capabilities = append(capabilities, resource.Capability{
		Operation: resource.OperationSourceUpdates,
		Scope:     resource.QueryScope{},
		Guarantee: resource.ContinuityBestEffort,
	})
	return resource.ResourceType{
		Type:                  typ,
		DisplayName:           label,
		Description:           "Flux " + noun + " objects.",
		IdentityDimensions:    []resource.Dimension{},
		QueryDimensions:       []resource.Dimension{},
		Representations:       []resource.Representation{nativeRepresentation()},
		DefaultRepresentation: representationID,
		Capabilities:          capabilities,
	}
}

// connectionMetadata publishes the kinds whose API group did not answer, so a page can say its counts are partial.
func connectionMetadata(_ context.Context, _ types.Connection, client *fluxClient) (resource.ConnectionMetadataUpdate, error) {
	update := resource.ConnectionMetadataUpdate{Set: map[string]resource.ConnectionMetadataObservation{}}
	if client == nil {
		return update, nil
	}
	unread := client.unreadKinds()
	values := make([]any, len(unread))
	for i, kind := range unread {
		values[i] = kind
	}
	update.Set[FactUnreadKinds] = resource.ConnectionMetadataObservation{State: "success", Value: values, ObservedAt: time.Now().UTC()}
	return update, nil
}

// FactUnreadKinds is the connection fact that lists the Flux kinds whose API group did not answer.
const FactUnreadKinds = "flux.unread_kinds"

// kindRegistration binds the callbacks of one kind.
func kindRegistration(kind, typ string, actions []sdkaction.Descriptor) resource.Registration[fluxClient] {
	r := resource.Registration[fluxClient]{
		Type: typ,
		Get: func(ctx context.Context, c *fluxClient, req resource.GetRequest) (resource.Record, error) {
			return getRecord(ctx, c, kind, req)
		},
		Enumerate: func(ctx context.Context, c *fluxClient, req resource.EnumerateRequest) (resource.SourcePage, error) {
			return enumerate(ctx, c, kind, req)
		},
		Source: func(ctx context.Context, c *fluxClient, req resource.SourceRequest, emit resource.SourceEmitter) error {
			return source(ctx, c, kind, req, emit)
		},
		ErrorClassifier: classifier{},
	}
	if len(actions) > 0 {
		r.Actions = actions
		r.Action = func(ctx context.Context, c *fluxClient, req resource.ActionRequest) (resource.Value, error) {
			return runInstanceAction(ctx, c, kind, req)
		}
	}
	return r
}

// entry is one object of a list, as the record body holds it.
type entry struct {
	ID  string
	Raw []byte
}

// fetch lists every object of the kind, as bodies.
func fetch(ctx context.Context, c *fluxClient, kind string) ([]entry, error) {
	namespace := ""
	if kind == kindController {
		namespace = controllerNamespace
	}
	objects, err := c.list(ctx, kind, namespace)
	if err != nil {
		return nil, err
	}
	entries := make([]entry, 0, len(objects))
	for _, object := range objects {
		if kind == kindController && !isControllerDeployment(object) {
			continue
		}
		e, err := entryOf(kind, object)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// entryOf makes the body of an object: the object itself, without the noise of managed fields, and the omniview member.
func entryOf(kind string, object map[string]any) (entry, error) {
	meta := objectMap(object["metadata"])
	if meta == nil {
		return entry{}, resource.NewError("PROVIDER_ERROR", "The cluster returned an object with no metadata.")
	}
	delete(meta, "managedFields")
	if kind == kindController {
		withControllerOmniview(object)
	} else {
		withOmniview(kind, object)
	}
	raw, err := json.Marshal(object)
	if err != nil {
		return entry{}, &resource.ResourceOperationError{Err: err, Code: "PROVIDER_ERROR", Message: "The cluster returned an object that cannot be read."}
	}
	return entry{ID: stringField(meta, "namespace") + "/" + stringField(meta, "name"), Raw: raw}, nil
}

func reference(provider, authority, typ, id string) resource.ResourceReference {
	return resource.ResourceReference{Address: resource.ResourceAddress{
		Provider: provider, Authority: authority, Type: typ, Scope: []resource.ScopeEntry{}, ID: id,
	}}
}

func record(ref resource.ResourceReference, e entry) (resource.Record, error) {
	body, err := resource.JSONToValue(e.Raw)
	if err != nil {
		return resource.Record{}, &resource.ResourceOperationError{Err: err, Code: "PROVIDER_ERROR", Message: "The cluster returned an object that cannot be read."}
	}
	return resource.Record{
		Reference:      ref,
		Body:           body,
		Representation: nativeRepresentation(),
		Coverage:       resource.Coverage{Kind: "complete"},
	}, nil
}

// splitID splits "<namespace>/<name>".
func splitID(id string) (namespace, name string, ok bool) {
	namespace, name, ok = strings.Cut(id, "/")
	return namespace, name, ok && namespace != "" && name != "" && !strings.Contains(name, "/")
}

func getRecord(ctx context.Context, c *fluxClient, kind string, req resource.GetRequest) (resource.Record, error) {
	id := req.Reference.Address.ID
	namespace, name, ok := splitID(id)
	if !ok {
		return resource.Record{}, resource.NewError("NOT_FOUND", "No "+kind+" with ID "+id+" exists in this cluster.")
	}
	def, _ := kindByName(kind)
	if kind == kindController {
		object, err := c.getDeployment(ctx, namespace, name)
		if err != nil {
			return resource.Record{}, err
		}
		if !isControllerDeployment(object) {
			return resource.Record{}, resource.NewError("NOT_FOUND", "No Flux controller with ID "+id+" exists in this cluster.")
		}
		e, err := entryOf(kind, object)
		if err != nil {
			return resource.Record{}, err
		}
		return record(req.Reference, e)
	}
	object, err := c.get(ctx, def, namespace, name)
	if err != nil {
		return resource.Record{}, err
	}
	e, err := entryOf(kind, object)
	if err != nil {
		return resource.Record{}, err
	}
	return record(req.Reference, e)
}

func (c *fluxClient) getDeployment(ctx context.Context, namespace, name string) (map[string]any, error) {
	return c.get(ctx, kindDef{Kind: kindController}, namespace, name)
}

// enumerate pages through the kind sorted by ID. The cursor is the last ID of the previous page, so an object added
// or removed between pages shifts no other object onto or off a page.
func enumerate(ctx context.Context, c *fluxClient, kind string, req resource.EnumerateRequest) (resource.SourcePage, error) {
	entries, err := fetch(ctx, c, kind)
	if err != nil {
		return resource.SourcePage{}, err
	}
	slices.SortFunc(entries, func(a, b entry) int { return strings.Compare(a.ID, b.ID) })
	start := 0
	if req.Cursor != nil {
		after := *req.Cursor
		start, _ = slices.BinarySearchFunc(entries, after, func(e entry, id string) int { return strings.Compare(e.ID, id) })
		if start < len(entries) && entries[start].ID == after {
			start++
		}
	}
	size := int(req.PageSize)
	if size == 0 || size > resource.MaxPageRecords {
		size = resource.MaxPageRecords
	}
	end := min(start+size, len(entries))
	target := req.Target
	records := make([]resource.Record, 0, end-start)
	for _, e := range entries[start:end] {
		rec, err := record(reference(target.Provider, target.Authority, target.Type, e.ID), e)
		if err != nil {
			return resource.SourcePage{}, err
		}
		records = append(records, rec)
	}
	total := strconv.Itoa(len(entries))
	page := resource.SourcePage{
		Records:     records,
		Count:       resource.Count{Kind: "exact", Value: &total},
		Coverage:    resource.Coverage{Kind: "complete"},
		Consistency: "bestEffort",
	}
	if end < len(entries) {
		next := entries[end-1].ID
		page.NextCursor = &next
	}
	return page, nil
}

// source gives a snapshot, then the differences of a poll every few seconds.
func source(ctx context.Context, c *fluxClient, kind string, req resource.SourceRequest, emit resource.SourceEmitter) error {
	p := &pollSource{kind: kind, client: c, target: req.Target, binding: req.Representation, emit: emit, maxBatchItems: int(req.Limits.MaxBatchItems), seen: map[string]seenEntry{}}
	if err := p.poll(ctx, true); err != nil {
		return err
	}
	if p.terminal {
		return nil
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := p.poll(ctx, false); err != nil {
				return err
			}
			if p.terminal {
				return nil
			}
		}
	}
}

type seenEntry struct {
	raw       []byte
	reference resource.ResourceReference
}

type pollSource struct {
	kind          string
	client        *fluxClient
	target        resource.ReadTarget
	binding       resource.Representation
	emit          resource.SourceEmitter
	seen          map[string]seenEntry
	maxBatchItems int
	terminal      bool
}

func (p *pollSource) terminate(ctx context.Context, reason, text string) error {
	if err := p.emit.Reset(ctx, reason, text); err != nil {
		return err
	}
	p.terminal = true
	return nil
}

func (p *pollSource) poll(ctx context.Context, initial bool) error {
	entries, err := fetch(ctx, p.client, p.kind)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if apierrors.IsUnauthorized(err) || apierrors.IsForbidden(err) {
			return classifier{}.ClassifyError(err)
		}
		fluxLog().Warnw(ctx, "source poll failed", "kind", p.kind)
		return p.terminate(ctx, resource.SourceResetSourceInvalidated, "Unable to list Flux resources.")
	}
	current := make(map[string]seenEntry, len(entries))
	observations := make([]resource.SourceObservation, 0, len(entries))
	var changes []resource.SourceChange
	for _, e := range entries {
		prev, known := p.seen[e.ID]
		if known && string(prev.raw) == string(e.Raw) {
			current[e.ID] = prev
			continue
		}
		rec, err := record(reference(p.target.Provider, p.target.Authority, p.target.Type, e.ID), e)
		if err != nil {
			return err
		}
		if rec.Representation != p.binding {
			return p.terminate(ctx, resource.SourceResetBindingChanged, "Source binding changed.")
		}
		current[e.ID] = seenEntry{raw: e.Raw, reference: rec.Reference}
		observation := resource.SourceObservation{Record: resource.CompactSourceRecord(rec)}
		if initial {
			observations = append(observations, observation)
		} else {
			changes = append(changes, resource.SourceChange{Kind: resource.SourceChangeUpsert, Observation: &observation})
		}
	}
	if initial {
		if err := p.emit.Snapshot(ctx, observations); err != nil {
			return err
		}
		coverage := resource.SourceCoverage{Enumeration: resource.EnumerationExhausted, Consistency: resource.ConsistencyBestEffort, Limitations: []string{"5s polling diff; intermediate states between polls are not observed"}}
		if err := p.emit.EndSnapshot(ctx, coverage, resource.ContinuityBestEffort); err != nil {
			return err
		}
	} else {
		for id, prev := range p.seen {
			if _, ok := current[id]; !ok {
				ref := prev.reference
				changes = append(changes, resource.SourceChange{Kind: resource.SourceChangeRemove, Reference: &ref})
			}
		}
		for len(changes) > 0 {
			n := min(len(changes), p.maxBatchItems)
			if err := p.emitChanges(ctx, changes[:n]); err != nil {
				return err
			}
			changes = changes[n:]
		}
	}
	p.seen = current
	return nil
}

// emitChanges splits batches that the SDK's resource limits refuse.
func (p *pollSource) emitChanges(ctx context.Context, changes []resource.SourceChange) error {
	err := p.emit.Changes(ctx, changes, nil)
	if err == nil || len(changes) == 1 || resource.ErrorCode(err) != "RESOURCE_LIMIT" {
		return err
	}
	mid := len(changes) / 2
	if err := p.emitChanges(ctx, changes[:mid]); err != nil {
		return err
	}
	return p.emitChanges(ctx, changes[mid:])
}

// classifier maps failures of the cluster to the public errors of the SDK. The words are fixed: what the cluster says
// can hold things a person never meant to share.
type classifier struct{}

func (classifier) ClassifyError(err error) error {
	var operation *resource.ResourceOperationError
	if errors.As(err, &operation) {
		return err
	}
	var notServed *errNotServed
	switch {
	case errors.As(err, &notServed):
		return &resource.ResourceOperationError{Err: err, Code: "UNSUPPORTED", Title: "Not installed", Message: "The cluster does not serve " + notServed.kind + "."}
	case apierrors.IsNotFound(err):
		return &resource.ResourceOperationError{Err: err, Code: "NOT_FOUND", Title: "Not found", Message: "The object does not exist in this cluster."}
	case apierrors.IsUnauthorized(err):
		return &resource.ResourceOperationError{Err: err, Code: "UNAUTHORIZED", Title: "Unauthorized", Message: "The cluster rejected the credentials of this kubeconfig context."}
	case apierrors.IsForbidden(err):
		return &resource.ResourceOperationError{Err: err, Code: "FORBIDDEN", Title: "Forbidden", Message: "This kubeconfig context may not do that on the cluster."}
	case apierrors.IsConflict(err):
		return &resource.ResourceOperationError{Err: err, Code: "CONFLICT", Title: "Conflict", Message: "The object changed while it was being written."}
	case apierrors.IsInvalid(err), apierrors.IsBadRequest(err):
		return &resource.ResourceOperationError{Err: err, Code: "INVALID_INPUT", Title: "Rejected by the cluster", Message: "The cluster rejected the request."}
	case apierrors.IsTimeout(err), apierrors.IsServerTimeout(err):
		return &resource.ResourceOperationError{Err: err, Code: "TIMEOUT", Title: "Timed out", Message: "The cluster did not answer in time."}
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	}
	return &resource.ResourceOperationError{Err: err, Code: "PROVIDER_ERROR", Title: "Cluster error", Message: "The cluster could not be read."}
}
