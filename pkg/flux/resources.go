// Package flux serves Flux CD's custom resources, and the Deployments that run Flux, from the clusters of the
// kubeconfig files the person lists.
package flux

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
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

// The query dimensions of every Flux type.
const (
	DimensionNamespace = "namespace"
	DimensionID        = "id"
)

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
	// client is the client whose discovery found them.
	client *fluxClient
	served []kindDef
	unread []string
}

func (s *catalogState) set(connection string, facts catalogFacts) {
	s.mu.Lock()
	s.byConnection[connection] = facts
	s.mu.Unlock()
}

// forget drops what the client found. The teardown of a start that came to nothing can come after the next start of the
// connection, whose facts stay.
func (s *catalogState) forget(connection string, client *fluxClient) {
	s.mu.Lock()
	if s.byConnection[connection].client == client {
		delete(s.byConnection, connection)
	}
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
				// A start that is over records nothing: the next one may have.
				if err := ctx.Err(); err != nil {
					return err
				}
				state.set(connection.ID, catalogFacts{client: client, served: client.servedKinds(), unread: client.unreadKinds()})
				return nil
			},
			OnStop: func(_ context.Context, connection types.Connection, client *fluxClient) error {
				state.forget(connection.ID, client)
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
	// Every capability serves every value of both dimensions; a request narrows by them.
	served := func() resource.QueryScope {
		return resource.QueryScope{
			{Dimension: DimensionNamespace, Match: resource.ScopeAny},
			{Dimension: DimensionID, Match: resource.ScopeAny},
		}
	}
	capabilities := make([]resource.Capability, 0, len(operations)+1)
	for _, op := range operations {
		capabilities = append(capabilities, resource.Capability{Operation: op, Scope: served()})
	}
	capabilities = append(capabilities, resource.Capability{
		Operation: resource.OperationSourceUpdates,
		Scope:     served(),
		Guarantee: resource.ContinuityBestEffort,
	})
	return resource.ResourceType{
		Type:               typ,
		DisplayName:        label,
		Description:        "Flux " + noun + " objects.",
		IdentityDimensions: []resource.Dimension{},
		// The namespace narrows a read to one namespace. The id (`<namespace>/<name>`) selects one record, so a page reads one object with a get and a watch of its name and never lists the kind.
		QueryDimensions: []resource.Dimension{
			{Name: DimensionNamespace},
			{Name: DimensionID, SelectsID: true},
		},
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
	case errors.Is(err, context.DeadlineExceeded):
		return &resource.ResourceOperationError{Err: err, Code: "TIMEOUT", Title: "Timed out", Message: "The operation timed out."}
	case errors.Is(err, context.Canceled):
		return err
	}
	return &resource.ResourceOperationError{Err: err, Code: "PROVIDER_ERROR", Title: "Cluster error", Message: "The cluster could not be read."}
}
