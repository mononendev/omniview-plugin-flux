# Flux CD plugin

Flux CD for Omniview: an Overview of a cluster's Flux resources, a list and a page for every Flux kind, and actions to reconcile, suspend and resume.

Flux reads clusters from kubeconfig files itself, as the Kubernetes plugin does. It no longer borrows the Kubernetes plugin's connection, so its pages, lists and buttons work on their own. Its connections have the same ids and keys as the Kubernetes plugin's connections for the same kubeconfig contexts, so Omniview treats them as the same clusters.

## What it does

- **Clusters.** The page Flux opens on: each cluster of the kubeconfig files with its state, and Open.
- **Overview.** The page a connection opens: the Flux controllers (version and readiness), the counts of Flux resources by state, and a table of every deploy and source object, worst state first, with its revision and age; a row's menu offers Reconcile, Reconcile with source, Suspend and Resume as the kind allows. A kind that cannot be read (say, RBAC forbids Buckets) is named in a notice and the rest is drawn; the page fails as a whole only when the connection does or every kind does. When a Flux API group does not answer, a notice names the kinds that could not be read and says the counts are partial.
- **Lists and pages.** The sidebar groups the 13 Flux kinds as Deploy (Kustomization, HelmRelease), Sources (GitRepository, OCIRepository, HelmRepository, HelmChart, Bucket), Notifications (Alert, Provider, Receiver) and Image automation (ImageRepository, ImagePolicy, ImageUpdateAutomation). Only the kinds the cluster serves are listed. A page of one object shows its status, interval, what is particular to its kind, its conditions and labels, and the object as JSON. A reference to another Flux object opens that object's page.
- **Actions.** *Reconcile*, *Reconcile with source* (Kustomization, HelmRelease, HelmChart), *Suspend* and *Resume* are actions of the Flux types. Omniview offers them on rows and on the header of an object's page, and AI agents can run them. *Flux status* is a connection action for agents.
- **From the Kubernetes cluster view.** When a cluster serves Flux's Kustomization type, the Kubernetes status bar shows **Flux**; pressing it opens Flux's Overview for the same cluster in a new tab. The Kubernetes cluster overview says "Flux: Installed".

## Live updates

Each list is one LIST and then a WATCH from its resourceVersion (client-go's RetryWatcher). If the watch cannot be resumed the kind is listed again and the difference is sent. A page of one object watches only that object, by name. Records carry the object's uid as incarnation and its resourceVersion as source revision. Reads narrow by the `namespace` and `id` query dimensions.

## Connections

The setting **Kubeconfig files** (default `~/.kube/config`) lists the kubeconfig files to read. Each context becomes a connection. A file that cannot be read is skipped and the others still load. Set the same list in the Kubernetes plugin to see the same clusters in both.

## Agent actions

| Agent tool | Action | What it does |
| --- | --- | --- |
| `flux_status` | `status` (connection action) | Lists suspended, stalled, failing and not-ready objects, with their reason and message. Parameters: `namespace`, `kinds`. |
| `flux_reconcile` | `reconcile`, `reconcile-with-source` (instance actions) | Sets `reconcile.fluxcd.io/requestedAt`; with a source, annotates the source first. Parameters: `wait_for_ready`, `timeout_seconds` (1 to 90, 60 when omitted). |
| `flux_suspend` | `suspend` | Sets `spec.suspend: true`. |
| `flux_resume` | `resume` | Sets `spec.suspend: false` and requests a reconcile. Parameters as `reconcile`. |

## Requirements

Flux needs Omniview 0.37.0 or later, the first host that reads `extensions.v2.json`. It is built on plugin-sdk v0.86.0 and the new UI (`@omniviewdev/kit`, `@omniviewdev/runtime` `ui/v2`).

## Development

```sh
GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test ./...
cd ui && pnpm install && pnpm typecheck && pnpm lint && pnpm test && pnpm build
hack/package.sh 0.0.0 linux_amd64        # builds, packs and verifies dist/flux-linux_amd64.tar.gz
```

`hack/package.sh` builds `ov` from `tools/ov`, which pins the SDK and repeats its `replace` lines, then packs with `ov plugin pack` and checks each archive with `ov plugin verify`.

## Releases

Every release, prereleases included, needs release notes in `docs/releases/<version>.md`, committed before tagging. The publish workflow fails before the build if the file is missing or has only headings or comments, including on a dry run. Feature-channel builds do not need it. Every publish workflow sets the minimum Omniview version to 0.37.0.
