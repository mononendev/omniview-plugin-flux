import { Button, DataView, KindTile, Notice, PageHeader, ResourceCard, SearchField, Stack, Status, WorkspaceToolbar, type DataViewState } from '@omniviewdev/kit';
import type { ConnectionV1, ConnectionVerbResultV1, CustomPageContextV1, CustomPageV1 } from '@omniviewdev/runtime/ui/pages/v1';
import { useState, useSyncExternalStore } from 'react';

import { PLUGIN_NAME, TILE } from '../plugin';

export const LANDING_PAGE = 'landing';

/** What the page lists: the connections, still being read, a list that could not be read, no cluster at all, or none that the search leaves. */
export function landingState(view: { readonly loaded: boolean; readonly failed: boolean; readonly total: number; readonly shown: number }, refresh: () => void, openSettings: (() => void) | undefined): DataViewState {
  if (!view.loaded) return { kind: 'loading' };
  if (view.total > 0) return view.shown === 0 ? { kind: 'no-match' } : { kind: 'ready' };
  if (view.failed) return { kind: 'error', title: "Couldn't read connections", onRetry: refresh };
  return {
    kind: 'empty',
    title: 'No clusters found',
    hint: "Clusters are read from the kubeconfig files listed in this plugin's settings.",
    ...(openSettings === undefined ? {} : { action: { label: 'Open settings', onSelect: openSettings } }),
  };
}

/** The plugin's clusters, a card each, in the host's own words. The host's list is the state: the page keeps only what the last press came to. */
function Landing({ context }: { readonly context: CustomPageContextV1 }) {
  const { connections, settings } = context;
  const view = useSyncExternalStore(connections.subscribe, connections.getSnapshot);
  const [failure, setFailure] = useState<string | undefined>(undefined);
  const [query, setQuery] = useState('');
  const terms = query.trim().toLowerCase();
  const shown = view.connections.filter((connection) => connection.name.toLowerCase().includes(terms));

  const refresh = () => {
    void connections.refresh();
  };
  const tell = (connection: ConnectionV1, answer: Promise<ConnectionVerbResultV1>) => {
    setFailure(undefined);
    void answer.then((result) => {
      if (!result.ok && result.cancelled !== true) setFailure(`${connection.name}: ${result.reason}`);
    });
  };

  return (
    <DataView<ConnectionV1>
      label="Clusters"
      header={
        <Stack gap={8}>
          <PageHeader title={PLUGIN_NAME} subtitle="Clusters" tile={TILE} commands={{ utility: { id: 'refresh', label: 'Refresh clusters', icon: 'refresh', onSelect: refresh } }} />
          {failure === undefined ? null : (
            <Notice tone="warning" live="status" dismiss={{ label: 'Dismiss', onDismiss: () => setFailure(undefined) }}>
              {failure}
            </Notice>
          )}
        </Stack>
      }
      toolbar={
        <WorkspaceToolbar label="Cluster tools">
          <SearchField label="Filter clusters" placeholder="Filter clusters" value={query} onValueChange={setQuery} />
        </WorkspaceToolbar>
      }
      cards={{
        items: shown,
        getKey: (connection) => connection.key,
        renderCard: (connection) => {
          const busy = connection.busy === undefined ? {} : { disabledReason: connection.word };
          return (
            <ResourceCard
              title={connection.name}
              lead={<KindTile icon={TILE.icon} tone={TILE.tone} size={20} />}
              status={<Status role={connection.busy === undefined ? connection.role : 'progress'}>{connection.word}</Status>}
              meta={connection.reason ?? connection.description}
              metrics={[]}
              actions={
                <>
                  <Button size="row" icon="arrow-right" {...busy} onClick={() => tell(connection, connections.open(connection.key))}>
                    Open
                  </Button>
                  {connection.state === 'connected' ? (
                    <Button size="row" variant="ghost" icon="unplug" {...busy} onClick={() => tell(connection, connections.disconnect(connection.key))}>
                      Disconnect
                    </Button>
                  ) : null}
                </>
              }
            />
          );
        },
      }}
      footer={{ shown: shown.length, total: { kind: 'exact', value: view.connections.length }, noun: 'cluster', plural: 'clusters' }}
      state={landingState({ loaded: view.loaded, failed: view.failed, total: view.connections.length, shown: shown.length }, refresh, settings === undefined ? undefined : () => settings.open())}
    />
  );
}

/** The page the window opens when Flux is opened and no cluster is named. */
export const landingPage = { kind: 'custom', scope: 'plugin', title: PLUGIN_NAME, icon: TILE.icon, layout: 'pane', Body: Landing } satisfies CustomPageV1;
