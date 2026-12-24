import type { ContributionV1, PageV1 } from '@omniviewdev/runtime/ui/pages/v1';

import { FLUX_KINDS, OVERVIEW_PAGE, PROVIDER, kindByType } from './kinds';
import { detailPage } from './pages/detail';
import { listPage } from './pages/list';
import { overviewPage } from './pages/overview';
import { PLUGIN_NAME, TILE } from './plugin';
import { sidebarNodes, useSidebarNodes } from './sidebar';

/** The list and the detail page of every kind, by page id. */
function kindPages(): Record<string, PageV1> {
  const pages: Record<string, PageV1> = {};
  for (const kind of FLUX_KINDS) {
    pages[kind.listPage] = listPage(kind);
    pages[kind.detailPage] = detailPage(kind);
  }
  return pages;
}

// The bundle's one export: what this plugin contributes to the new shell (contribution contract, version 1). Flux reads the clusters of its own kubeconfig files, as the Kubernetes plugin does, under the same connection
// ids, so a connection of Flux and one of Kubernetes to one cluster are one cluster to the host. A connection opens on its Overview; every kind has a list and a page of one object.
export const contributionV1 = {
  plugin: { name: PLUGIN_NAME, accent: TILE.tone },
  rail: { icon: TILE.icon, label: PLUGIN_NAME },
  sidebar: {
    label: `${PLUGIN_NAME} resources`,
    title: PLUGIN_NAME,
    nodes: sidebarNodes(),
    useNodes: useSidebarNodes,
  },
  pages: { [OVERVIEW_PAGE]: overviewPage, ...kindPages() },
  home: OVERVIEW_PAGE,
  palette: {
    // A resource found by the palette opens its detail page. The id of a record is `<namespace>/<name>`.
    resourceTarget: (address) => {
      const kind = address.provider === PROVIDER ? kindByType(address.type) : undefined;
      const [namespace, name] = address.id.split('/');
      return kind === undefined || namespace === undefined || name === undefined ? undefined : { page: kind.detailPage, params: { namespace, name } };
    },
  },
} satisfies ContributionV1;
