package flux

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	resource "github.com/omniviewdev/plugin-sdk/pkg/resource/v2"
)

// entry is one object of a list, as the record body holds it.
type entry struct {
	ID  string
	Raw []byte
	// UID and ResourceVersion are the identity and the version the cluster gives the object: the record's incarnation and source revision.
	UID             string
	ResourceVersion string
}

// scopeFilter is what a read's query scope selects: the namespaces and the ids, nil for any.
type scopeFilter struct {
	namespaces *[]string
	ids        *[]string
}

func scopeOf(scope resource.QueryScope) scopeFilter {
	var f scopeFilter
	for _, c := range scope {
		if c.Match != resource.ScopeOneOf || c.Values == nil {
			continue
		}
		switch c.Dimension {
		case DimensionNamespace:
			f.namespaces = c.Values
		case DimensionID:
			f.ids = c.Values
		}
	}
	return f
}

// namespace is the one namespace a read can be made in, or "" for every namespace.
func (f scopeFilter) namespace() string {
	if f.namespaces != nil && len(*f.namespaces) == 1 {
		return (*f.namespaces)[0]
	}
	return ""
}

// match reports whether the object `<namespace>/<name>` is in the scope.
func (f scopeFilter) match(id string) bool {
	if f.ids != nil && !slices.Contains(*f.ids, id) {
		return false
	}
	if f.namespaces != nil {
		ns, _, _ := strings.Cut(id, "/")
		return slices.Contains(*f.namespaces, ns)
	}
	return true
}

// none is true when the scope selects nothing at all (an empty oneOf).
func (f scopeFilter) none() bool {
	return (f.namespaces != nil && len(*f.namespaces) == 0) || (f.ids != nil && len(*f.ids) == 0)
}

// fetch lists the objects of the kind that the filter selects, as bodies, and the resourceVersion of the list.
func fetch(ctx context.Context, c *fluxClient, kind string, f scopeFilter, fieldSelector string) ([]entry, string, error) {
	if f.none() {
		return nil, "", nil
	}
	namespace := f.namespace()
	if kind == kindController {
		// The Flux controllers are read in one namespace only.
		if namespace != "" && namespace != controllerNamespace {
			return nil, "", nil
		}
		namespace = controllerNamespace
	}
	objects, version, err := c.listAll(ctx, kind, namespace, fieldSelector)
	if err != nil {
		return nil, "", err
	}
	entries := make([]entry, 0, len(objects))
	for _, object := range objects {
		e, ok, err := entryFor(kind, object)
		if err != nil {
			return nil, "", err
		}
		if ok && f.match(e.ID) {
			entries = append(entries, e)
		}
	}
	return entries, version, nil
}

// entryFor makes the entry of an object, and says whether the kind serves it: a Deployment that is no Flux controller is not served.
func entryFor(kind string, object map[string]any) (entry, bool, error) {
	if kind == kindController && !isControllerDeployment(object) {
		return entry{}, false, nil
	}
	e, err := entryOf(kind, object)
	return e, err == nil, err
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
	return entry{
		ID:              stringField(meta, "namespace") + "/" + stringField(meta, "name"),
		Raw:             raw,
		UID:             stringField(meta, "uid"),
		ResourceVersion: stringField(meta, "resourceVersion"),
	}, nil
}

func reference(provider, authority, typ, id string) resource.ResourceReference {
	return resource.ResourceReference{Address: resource.ResourceAddress{
		Provider: provider, Authority: authority, Type: typ, Scope: []resource.ScopeEntry{}, ID: id,
	}}
}

// withIdentity gives the reference the incarnation of the object, so that an object deleted and made again under one name is not taken for the same one.
func (e entry) withIdentity(ref resource.ResourceReference) resource.ResourceReference {
	if e.UID != "" {
		uid := e.UID
		ref.Incarnation = &uid
	}
	return ref
}

func (e entry) revision() *string {
	if e.ResourceVersion == "" {
		return nil
	}
	rv := e.ResourceVersion
	return &rv
}

func record(ref resource.ResourceReference, e entry) (resource.Record, error) {
	body, err := resource.JSONToValue(e.Raw)
	if err != nil {
		return resource.Record{}, &resource.ResourceOperationError{Err: err, Code: "PROVIDER_ERROR", Message: "The cluster returned an object that cannot be read."}
	}
	return resource.Record{
		Reference:      e.withIdentity(ref),
		Body:           body,
		Representation: nativeRepresentation(),
		Coverage:       resource.Coverage{Kind: "complete"},
		SourceRevision: e.revision(),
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
	var object map[string]any
	var err error
	if kind == kindController {
		object, err = c.get(ctx, kindDef{Kind: kindController}, namespace, name)
	} else {
		object, err = c.get(ctx, def, namespace, name)
	}
	if err != nil {
		return resource.Record{}, err
	}
	e, served, err := entryFor(kind, object)
	if err != nil {
		return resource.Record{}, err
	}
	if !served {
		return resource.Record{}, resource.NewError("NOT_FOUND", "No Flux controller with ID "+id+" exists in this cluster.")
	}
	// A reference that names an incarnation reads that one: another object at the address is not it.
	if want := req.Reference.Incarnation; want != nil && *want != e.UID {
		return resource.Record{}, resource.NewError("NOT_FOUND", "The object has been replaced since it was read.")
	}
	return record(req.Reference, e)
}

// enumerate pages through the kind sorted by ID. The cursor is the last ID of the previous page, so an object added
// or removed between pages shifts no other object onto or off a page.
func enumerate(ctx context.Context, c *fluxClient, kind string, req resource.EnumerateRequest) (resource.SourcePage, error) {
	entries, _, err := fetch(ctx, c, kind, scopeOf(req.Target.Scope), "")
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
