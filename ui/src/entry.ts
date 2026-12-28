import type { ContributionV1 } from '@omniviewdev/runtime/ui/pages/v1';

import { FLUX_KINDS, OVERVIEW_PAGE, PROVIDER, kindByType } from './kinds';
import { detailPage } from './pages/detail';
import { LANDING_PAGE, landingPage } from './pages/landing';
import { listPage } from './pages/list';
import { overviewPage } from './pages/overview';
import { PLUGIN_NAME, TILE } from './plugin';
import { sidebarNodes, useSidebarNodes } from './sidebar';

// The bundle's one export: what this plugin contributes to the new shell (contribution contract, version 1). Flux reads the clusters of its own kubeconfig files, as the Kubernetes plugin does, under the same connection
// ids, so a connection of Flux and one of Kubernetes to one cluster are one cluster to the host. The plugin opens on its landing, the clusters; a connection opens on its Overview; every kind has a list and a page of one object.
export const contributionV1 = {
  plugin: { name: PLUGIN_NAME, accent: TILE.tone },
  rail: { icon: TILE.icon, label: PLUGIN_NAME },
  sidebar: {
    label: `${PLUGIN_NAME} resources`,
    title: PLUGIN_NAME,
    nodes: sidebarNodes(),
    useNodes: useSidebarNodes,
  },
  pages: {
    [LANDING_PAGE]: landingPage,
    [OVERVIEW_PAGE]: overviewPage,
    ...Object.fromEntries(FLUX_KINDS.flatMap((kind) => [[kind.listPage, listPage(kind)], [kind.detailPage, detailPage(kind)]])),
  },
  home: OVERVIEW_PAGE,
  landing: LANDING_PAGE,
  palette: {
    // A resource found by the palette opens its detail page. The id of a record is `<namespace>/<name>`.
    resourceTarget: (address) => {
      const kind = address.provider === PROVIDER ? kindByType(address.type) : undefined;
      const [namespace, name] = address.id.split('/');
      return kind === undefined || namespace === undefined || name === undefined ? undefined : { page: kind.detailPage, params: { namespace, name } };
    },
  },
} satisfies ContributionV1;
