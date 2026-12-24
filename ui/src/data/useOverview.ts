import { useMemo } from 'react';

import { CONTROLLER_TYPE, kindByName, type FluxKind } from '../kinds';
import { hasFlux, useFluxConnection, useUnreadKinds, type FluxConnection } from './connection';
import { byAttention, controllersOf, countStates, rowsOf, type ControllerRow, type Counts, type FluxRow } from './rows';
import { useRecords, type RecordsRead } from './useRecords';

const must = (name: string): FluxKind => {
  const kind = kindByName(name);
  if (kind === undefined) throw new Error(`${name} is not a Flux kind`);
  return kind;
};

const KUSTOMIZATION = must('Kustomization');
const HELM_RELEASE = must('HelmRelease');
const GIT_REPOSITORY = must('GitRepository');
const OCI_REPOSITORY = must('OCIRepository');
const HELM_REPOSITORY = must('HelmRepository');
const HELM_CHART = must('HelmChart');
const BUCKET = must('Bucket');

export type Overview = {
  readonly connection: FluxConnection;
  /** The cluster serves at least one Flux custom resource. */
  readonly installed: boolean;
  /** Something is still on its way: the connection, or a read of a kind the cluster serves. */
  readonly loading: boolean;
  /** The first failure of a read, in the host's words. */
  readonly failure: string | undefined;
  readonly retry: () => void;
  /** Every deploy and source object, worst state first. */
  readonly rows: readonly FluxRow[];
  /** The deploy and source kinds, with their rows. */
  readonly groups: ReadonlyArray<{ readonly title: string; readonly kinds: readonly FluxKind[]; readonly counts: Counts; readonly page: string | undefined }>;
  readonly counts: Counts;
  readonly controllers: readonly ControllerRow[];
  /** The controllers' list is read, whatever it holds. */
  readonly controllersKnown: boolean;
  /** The Flux kinds whose API group the cluster did not answer for. */
  readonly unread: readonly string[];
};

/**
 * What the Overview reads: the connection, the deploy and source kinds, the controllers and the kinds the backend could not read. The reads are one hook call each, in a fixed order, because a hook is never called in a loop.
 */
export function useOverview(plugin: string, connectionID: string | undefined): Overview {
  const connection = useFluxConnection(plugin, connectionID);
  const kustomizations = useRecords(connection, KUSTOMIZATION.type);
  const helmReleases = useRecords(connection, HELM_RELEASE.type);
  const gitRepositories = useRecords(connection, GIT_REPOSITORY.type);
  const ociRepositories = useRecords(connection, OCI_REPOSITORY.type);
  const helmRepositories = useRecords(connection, HELM_REPOSITORY.type);
  const helmCharts = useRecords(connection, HELM_CHART.type);
  const buckets = useRecords(connection, BUCKET.type);
  const controllerRead = useRecords(connection, CONTROLLER_TYPE);
  const unread = useUnreadKinds(plugin, connectionID, connection.status === 'ready');

  const reads: ReadonlyArray<readonly [FluxKind, RecordsRead]> = useMemo(
    () => [
      [KUSTOMIZATION, kustomizations],
      [HELM_RELEASE, helmReleases],
      [GIT_REPOSITORY, gitRepositories],
      [OCI_REPOSITORY, ociRepositories],
      [HELM_REPOSITORY, helmRepositories],
      [HELM_CHART, helmCharts],
      [BUCKET, buckets],
    ],
    [kustomizations, helmReleases, gitRepositories, ociRepositories, helmRepositories, helmCharts, buckets],
  );

  const rows = useMemo(() => reads.flatMap(([kind, read]) => rowsOf(kind, read.records)).sort(byAttention), [reads]);
  const groups = useMemo(
    () => [
      { title: 'Kustomizations', kinds: [KUSTOMIZATION], page: KUSTOMIZATION.listPage },
      { title: 'HelmReleases', kinds: [HELM_RELEASE], page: HELM_RELEASE.listPage },
      { title: 'Sources', kinds: [GIT_REPOSITORY, OCI_REPOSITORY, HELM_REPOSITORY, HELM_CHART, BUCKET], page: undefined },
    ].map((group) => ({ ...group, counts: countStates(rows.filter((row) => group.kinds.includes(row.kind))) })),
    [rows],
  );
  const counts = useMemo(() => countStates(rows), [rows]);
  const controllers = useMemo(() => controllersOf(controllerRead.records), [controllerRead.records]);

  const served = reads.filter(([, read]) => read.served);
  const failed = reads.map(([, read]) => read.state).find((state) => state.kind === 'failed');
  const loading = connection.status === 'loading' || served.some(([, read]) => read.state.kind === 'loading');
  const failure = connection.status === 'failed' ? connection.message : failed?.kind === 'failed' ? failed.message : undefined;
  return {
    connection,
    installed: hasFlux(connection.types),
    loading,
    failure,
    retry: connection.status === 'failed' ? connection.retry : failed?.kind === 'failed' ? (failed.retry ?? connection.retry) : connection.retry,
    rows,
    groups,
    counts,
    controllers,
    controllersKnown: controllerRead.served && controllerRead.state.kind === 'ready',
    unread,
  };
}
