import { listSourceStateOf, useBinding, type HostRecord, type ResourcesBinding } from '@omniviewdev/runtime/ui/v2';
import type { ListSource } from '@omniviewdev/runtime/ui/pages/v1';
import { useMemo } from 'react';

import type { FluxConnection } from './connection';

/** What a page reads of one type of the connection. */
export type RecordsRead = {
  /** The type is in the cluster's catalog. False says the cluster does not serve it, which is not a failure. */
  readonly served: boolean;
  /** The records, once the binding has them. Empty before that. */
  readonly records: readonly HostRecord[];
  readonly state: ListSource<never>['state'];
  /** The records are all of what the type has. */
  readonly complete: boolean;
  readonly refreshing: boolean;
  readonly refresh: () => Promise<void>;
};

const NONE: readonly HostRecord[] = [];
const noRefresh = async (): Promise<void> => {};

/**
 * Every record of one type of the connection, as a `resources` binding reads them. Nothing is read until the connection is connected and its catalog serves the type; a type the catalog lacks is `served: false` and an
 * empty, ready list, and the page says what that means for it.
 */
export function useRecords(connection: FluxConnection, type: string): RecordsRead {
  const { plugin, status, types } = connection;
  const served = status === 'ready' && types?.has(type) === true;
  const connectionID = connection.connection;
  const binding = useMemo<ResourcesBinding | undefined>(
    () => (served && connectionID !== undefined ? { source: 'resources', plugin, connection: connectionID, type } : undefined),
    [served, plugin, connectionID, type],
  );
  const result = useBinding(binding);
  const { refresh } = result;
  const retry = useMemo(
    () => () => {
      void refresh().catch(() => {});
    },
    [refresh],
  );

  if (status === 'failed') {
    return { served: false, records: NONE, state: { kind: 'failed', message: connection.message, retry: connection.retry }, complete: false, refreshing: false, refresh: noRefresh };
  }
  if (status === 'loading') {
    return { served: false, records: NONE, state: { kind: 'loading' }, complete: false, refreshing: false, refresh: noRefresh };
  }
  if (!served) {
    return { served: false, records: NONE, state: { kind: 'ready' }, complete: true, refreshing: false, refresh: noRefresh };
  }
  const records = result.data ?? NONE;
  const refreshing = result.state.phase === 'loading' && records.length > 0;
  return {
    served: true,
    records,
    state: listSourceStateOf(result.state, retry),
    complete: result.state.phase === 'ready' && result.state.coverage === 'complete',
    refreshing,
    refresh: async () => {
      try {
        await refresh();
      } catch {
        // A refresh that could not be taken is the binding's own failed state.
      }
    },
  };
}
