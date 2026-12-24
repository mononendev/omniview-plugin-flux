import { useConnectionMetadata, useConnectionReadiness, useResourceTypes } from '@omniviewdev/runtime/ui/v2';
import { useEffect, useMemo, useRef, useState } from 'react';

import { CONTROLLER_TYPE, FLUX_KINDS } from '../kinds';

/** The connection fact the backend publishes: the Flux kinds whose API group did not answer (`FactUnreadKinds` in `pkg/flux/resources.go`). */
export const UNREAD_KINDS_FACT = 'flux.unread_kinds';

/** What a page reads about the connection it is in, before it reads anything of Flux. */
export type FluxConnection = {
  readonly plugin: string;
  /** The connection the route names. Absent while the window has not chosen one: nothing is read. */
  readonly connection: string | undefined;
  /** What a person calls the connection, once it is known. */
  readonly name: string | undefined;
  /** `loading` until the connection is connected and its catalog is read; `failed` when either cannot be. */
  readonly status: 'loading' | 'failed' | 'ready';
  readonly message: string | undefined;
  /** Asks again for what failed. */
  readonly retry: () => void;
  /** The type ids the cluster serves, once the catalog is read. */
  readonly types: ReadonlySet<string> | undefined;
};

/**
 * The connection a page is read in: its readiness (a read never connects, so the page starts a connection it finds stopped) and the catalog of what the cluster serves. Everything a Flux page reads goes through it,
 * so that the lists, the detail pages and the Overview wait for, and fail with, the same thing.
 */
export function useFluxConnection(plugin: string, connection: string | undefined): FluxConnection {
  const named = connection !== undefined && connection !== '';
  const readiness = useConnectionReadiness({ pluginID: plugin, connectionID: connection ?? '', enabled: named });
  const { phase, connect } = readiness;
  // A page that finds its connection stopped asks for it once. A person who then disconnects it is not connected again: the page says so, with a Retry that connects.
  const asked = useStartedOnce(named && phase === 'disconnected', connection, connect);
  const route = useMemo(() => ({ connection: connection ?? '' }), [connection]);
  const connected = named && phase === 'connected';
  const { resourceTypes } = useResourceTypes({ pluginID: plugin, route, enabled: connected });
  const catalog = resourceTypes.data;
  const types = useMemo(() => (catalog === undefined ? undefined : new Set(catalog.map((type) => type.type))), [catalog]);
  const { retry } = readiness;
  const { refetch } = resourceTypes;
  const catalogFailed = resourceTypes.error !== null && resourceTypes.error !== undefined;
  const again = useMemo(
    () => () => {
      void (connected && catalogFailed ? refetch() : phase === 'disconnected' ? connect() : retry());
    },
    [connected, catalogFailed, phase, refetch, retry, connect],
  );

  const name = readiness.connection?.name;
  if (named && phase === 'disconnected' && asked) {
    return { plugin, connection, name, status: 'failed', message: 'The connection is not connected.', retry: again, types: undefined };
  }
  if (!named || phase === 'checking' || phase === 'disconnected' || phase === 'connecting') {
    return { plugin, connection, name, status: 'loading', message: undefined, retry: again, types: undefined };
  }
  if (phase !== 'connected') {
    return { plugin, connection, name, status: 'failed', message: readiness.message ?? 'The connection could not be opened.', retry: again, types: undefined };
  }
  if (catalogFailed) {
    return { plugin, connection, name, status: 'failed', message: 'The resource types of this cluster could not be read.', retry: again, types: undefined };
  }
  if (types === undefined) {
    return { plugin, connection, name, status: 'loading', message: undefined, retry: again, types: undefined };
  }
  return { plugin, connection, name, status: 'ready', message: undefined, retry: again, types };
}

/**
 * Starts the connection once for this page and connection while `when` holds, and says whether the host has answered: a connection that is stopped again after that is left stopped.
 */
export function useStartedOnce(when: boolean, connection: string | undefined, start: () => Promise<void>): boolean {
  const asking = useRef<string | undefined>(undefined);
  const [answeredFor, setAnsweredFor] = useState<string | undefined>(undefined);
  useEffect(() => {
    if (when && asking.current !== connection) {
      asking.current = connection;
      void start()
        .catch(() => {})
        .finally(() => setAnsweredFor(connection));
    }
  }, [when, connection, start]);
  return connection !== undefined && answeredFor === connection;
}

/** Whether the cluster has Flux: it serves at least one of its custom resources. */
export const hasFlux = (types: ReadonlySet<string> | undefined): boolean => FLUX_KINDS.some((kind) => types?.has(kind.type) === true);

/** Whether the cluster runs the Flux controllers' type. It always does: the backend serves it on every connection. */
export const servesControllers = (types: ReadonlySet<string> | undefined): boolean => types?.has(CONTROLLER_TYPE) === true;

/**
 * The Flux kinds whose API group the cluster did not answer for, from the connection's facts. An empty list when every group answered or when the fact is not known: a page says its counts are partial only for
 * what the backend says it could not read.
 */
export function useUnreadKinds(plugin: string, connection: string | undefined, enabled: boolean): readonly string[] {
  const { snapshot } = useConnectionMetadata({ pluginID: plugin, connectionID: connection, enabled: enabled && connection !== undefined });
  const entry = snapshot?.entries[UNREAD_KINDS_FACT];
  return useMemo(() => {
    if (entry === undefined || entry.state === 'unavailable' || !Array.isArray(entry.value)) {
      return [];
    }
    return entry.value.filter((kind): kind is string => typeof kind === 'string');
  }, [entry]);
}
