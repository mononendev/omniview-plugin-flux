import type { SidebarContextV1, SidebarNodeV1 } from '@omniviewdev/runtime/ui/pages/v1';
import { useResourceTypes } from '@omniviewdev/runtime/ui/v2';
import { useMemo } from 'react';

import { FLUX_KINDS, KIND_GROUPS, OVERVIEW_PAGE } from './kinds';

/** The sidebar of a connection: the Overview, then every kind, grouped as the Flux documentation groups them. */
export function sidebarNodes(served?: ReadonlySet<string>): readonly SidebarNodeV1[] {
  const groups = KIND_GROUPS.flatMap((group): SidebarNodeV1[] => {
    const children = FLUX_KINDS.filter((kind) => kind.group === group.id && (served === undefined || served.has(kind.type))).map(
      (kind): SidebarNodeV1 => ({ id: kind.listPage, label: kind.plural, icon: kind.icon, count: null, keywords: [kind.kind.toLowerCase()] }),
    );
    return children.length === 0 ? [] : [{ id: `group-${group.id}`, label: group.label, icon: 'folder', expanded: true, children }];
  });
  return [{ id: OVERVIEW_PAGE, label: 'Overview', icon: 'layout-template' }, ...groups];
}

/** What the cluster serves decides which kinds are listed; until its catalog is read the skeleton stays. */
export function useSidebarNodes(context: SidebarContextV1): readonly SidebarNodeV1[] | undefined {
  const connection = context.route.connection;
  const route = useMemo(() => ({ connection: connection ?? '' }), [connection]);
  const { resourceTypes } = useResourceTypes({ pluginID: context.plugin, route, enabled: connection !== undefined && connection !== '' });
  const catalog = resourceTypes.data;
  return useMemo(() => (catalog === undefined ? undefined : sidebarNodes(new Set(catalog.map((type) => type.type)))), [catalog]);
}
