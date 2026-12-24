package flux

import (
	"bytes"
	"context"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/watch"
	watchtools "k8s.io/client-go/tools/watch"

	resource "github.com/omniviewdev/plugin-sdk/pkg/resource/v2"
)

// relistDelay is how long a source waits before it lists again after its watch ended or a list failed. It doubles up to relistDelayMax while lists fail.
var (
	relistDelay    = time.Second
	relistDelayMax = 30 * time.Second
)

type seenEntry struct {
	raw       []byte
	reference resource.ResourceReference
}

// watchSource gives a snapshot of one kind, then its changes: one LIST, then a WATCH from the resourceVersion of that list, kept going by client-go's RetryWatcher.
// When the watch cannot be resumed (the version is too old, or the server dropped it for good) the kind is listed again and the difference with what the host was told is sent.
type watchSource struct {
	kind          string
	client        *fluxClient
	target        resource.ReadTarget
	binding       resource.Representation
	emit          resource.SourceEmitter
	maxBatchItems int
	filter        scopeFilter
	fieldSelector string
	seen          map[string]seenEntry
	snapshotSent  bool
}

func source(ctx context.Context, c *fluxClient, kind string, req resource.SourceRequest, emit resource.SourceEmitter) error {
	w := &watchSource{
		kind: kind, client: c, target: req.Target, binding: req.Representation, emit: emit,
		maxBatchItems: max(1, int(req.Limits.MaxBatchItems)), filter: scopeOf(req.Target.Scope), seen: map[string]seenEntry{},
	}
	if req.Point != nil {
		// One record: watch that object by its name, in its namespace, and nothing else.
		namespace, name, ok := splitID(req.Point.ID)
		if !ok {
			return resource.NewError("NOT_FOUND", "No "+kind+" with ID "+req.Point.ID+" exists in this cluster.")
		}
		w.filter = scopeFilter{namespaces: &[]string{namespace}, ids: &[]string{req.Point.ID}}
		w.fieldSelector = "metadata.name=" + name
	}
	return w.run(ctx)
}

func (w *watchSource) run(ctx context.Context) error {
	delay := relistDelay
	for {
		version, err := w.relist(ctx)
		switch {
		case err == nil:
			delay = relistDelay
			if err := w.watch(ctx, version); err != nil {
				return err
			}
		case ctx.Err() != nil:
			return ctx.Err()
		case apierrors.IsUnauthorized(err) || apierrors.IsForbidden(err):
			return classifier{}.ClassifyError(err)
		case !w.snapshotSent:
			fluxLog().Warnw(ctx, "source list failed", "kind", w.kind)
			return w.emit.Reset(ctx, resource.SourceResetSourceInvalidated, "Unable to list Flux resources.")
		default:
			fluxLog().Warnw(ctx, "source relist failed", "kind", w.kind)
			delay = min(delay*2, relistDelayMax)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// relist lists the kind and tells the host what it holds: the snapshot the first time, and afterwards what differs from what it was told.
func (w *watchSource) relist(ctx context.Context) (string, error) {
	entries, version, err := fetch(ctx, w.client, w.kind, w.filter, w.fieldSelector)
	if err != nil {
		return "", err
	}
	if version == "" || version == "0" {
		return "", resource.NewError("PROVIDER_ERROR", "The cluster gave no resource version for the list.")
	}
	current := make(map[string]seenEntry, len(entries))
	var observations []resource.SourceObservation
	var changes []resource.SourceChange
	for _, e := range entries {
		change, observation, err := w.observe(e)
		if err != nil {
			return "", err
		}
		current[e.ID] = seenEntry{raw: e.Raw, reference: observation.Record.Reference}
		if prev, known := w.seen[e.ID]; known && bytes.Equal(prev.raw, e.Raw) && w.snapshotSent {
			continue
		}
		observations = append(observations, observation)
		changes = append(changes, change)
	}
	if !w.snapshotSent {
		if err := w.emit.Snapshot(ctx, observations); err != nil {
			return "", err
		}
		coverage := resource.SourceCoverage{
			Enumeration: resource.EnumerationExhausted, Consistency: resource.ConsistencyBestEffort,
			Limitations: []string{"changes are watched; after an expired watch the kind is listed again, and states between the two lists are not observed"},
		}
		if err := w.emit.EndSnapshot(ctx, coverage, resource.ContinuityBestEffort); err != nil {
			return "", err
		}
		w.snapshotSent = true
		w.seen = current
		return version, nil
	}
	for id, prev := range w.seen {
		if _, ok := current[id]; !ok {
			ref := prev.reference
			changes = append(changes, resource.SourceChange{Kind: resource.SourceChangeRemove, Reference: &ref, SourceRevision: &version})
		}
	}
	if err := w.send(ctx, changes); err != nil {
		return "", err
	}
	w.seen = current
	return version, nil
}

// observe makes the observation of an entry and the upsert that carries it.
func (w *watchSource) observe(e entry) (resource.SourceChange, resource.SourceObservation, error) {
	rec, err := record(reference(w.target.Provider, w.target.Authority, w.target.Type, e.ID), e)
	if err != nil {
		return resource.SourceChange{}, resource.SourceObservation{}, err
	}
	observation := resource.SourceObservation{Record: resource.CompactSourceRecord(rec)}
	return resource.SourceChange{Kind: resource.SourceChangeUpsert, Observation: &observation}, observation, nil
}

// watcher is what the RetryWatcher watches through: the kind, in the namespace the read is narrowed to, with the read's field selector.
type watcher func(ctx context.Context, options metav1.ListOptions) (watch.Interface, error)

func (f watcher) WatchWithContext(ctx context.Context, options metav1.ListOptions) (watch.Interface, error) {
	return f(ctx, options)
}

// watch follows the kind from the version of the list until the watch cannot go on: it returns nil then, and the caller lists again.
func (w *watchSource) watch(ctx context.Context, version string) error {
	namespace := w.filter.namespace()
	if w.kind == kindController {
		namespace = controllerNamespace
	}
	retry, err := watchtools.NewRetryWatcherWithContext(ctx, version, watcher(func(ctx context.Context, options metav1.ListOptions) (watch.Interface, error) {
		options.FieldSelector = w.fieldSelector
		resourceClient, err := w.client.resourceFor(w.kind, namespace)
		if err != nil {
			return nil, err
		}
		return resourceClient.Watch(ctx, options)
	}))
	if err != nil {
		return nil
	}
	defer retry.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event, ok := <-retry.ResultChan():
			if !ok {
				return nil
			}
			switch event.Type {
			case watch.Added, watch.Modified, watch.Deleted:
				object, ok := event.Object.(*unstructured.Unstructured)
				if !ok {
					return nil
				}
				if err := w.apply(ctx, event.Type, object.Object); err != nil {
					return err
				}
			case watch.Error:
				// A watch that is refused is the person's to fix; any other end (an expired version, a server that dropped it) is answered by listing again.
				failure := apierrors.FromObject(event.Object)
				if apierrors.IsUnauthorized(failure) || apierrors.IsForbidden(failure) {
					return classifier{}.ClassifyError(failure)
				}
				return nil
			}
		}
	}
}

// apply tells the host what one watch event says.
func (w *watchSource) apply(ctx context.Context, kind watch.EventType, object map[string]any) error {
	e, served, err := entryFor(w.kind, object)
	if err != nil {
		return err
	}
	if !served {
		// A Deployment that no longer matches the Flux controllers is gone from the kind.
		meta := objectMap(object["metadata"])
		id := stringField(meta, "namespace") + "/" + stringField(meta, "name")
		return w.remove(ctx, id, stringField(meta, "resourceVersion"))
	}
	if !w.filter.match(e.ID) {
		return nil
	}
	if kind == watch.Deleted {
		return w.remove(ctx, e.ID, e.ResourceVersion)
	}
	if prev, known := w.seen[e.ID]; known && bytes.Equal(prev.raw, e.Raw) {
		return nil
	}
	change, observation, err := w.observe(e)
	if err != nil {
		return err
	}
	if observation.Record.Representation != w.binding {
		return w.emit.Reset(ctx, resource.SourceResetBindingChanged, "Source binding changed.")
	}
	w.seen[e.ID] = seenEntry{raw: e.Raw, reference: observation.Record.Reference}
	return w.send(ctx, []resource.SourceChange{change})
}

func (w *watchSource) remove(ctx context.Context, id, version string) error {
	prev, known := w.seen[id]
	if !known {
		return nil
	}
	delete(w.seen, id)
	ref := prev.reference
	change := resource.SourceChange{Kind: resource.SourceChangeRemove, Reference: &ref}
	if version != "" {
		change.SourceRevision = &version
	}
	return w.send(ctx, []resource.SourceChange{change})
}

// send splits changes into batches the session's limits take.
func (w *watchSource) send(ctx context.Context, changes []resource.SourceChange) error {
	for len(changes) > 0 {
		n := min(len(changes), w.maxBatchItems)
		if err := w.emitChanges(ctx, changes[:n]); err != nil {
			return err
		}
		changes = changes[n:]
	}
	return nil
}

// emitChanges splits batches that the SDK's resource limits refuse.
func (w *watchSource) emitChanges(ctx context.Context, changes []resource.SourceChange) error {
	err := w.emit.Changes(ctx, changes, nil)
	if err == nil || len(changes) == 1 || resource.ErrorCode(err) != "RESOURCE_LIMIT" {
		return err
	}
	mid := len(changes) / 2
	if err := w.emitChanges(ctx, changes[:mid]); err != nil {
		return err
	}
	return w.emitChanges(ctx, changes[mid:])
}
