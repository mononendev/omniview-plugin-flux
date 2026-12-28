import { admit } from '@omniviewdev/runtime/ui/testing';
import { typeVisualKey } from '@omniviewdev/runtime/ui/v2';
import { expect, test } from 'vitest';

import { contributionV1 } from './entry';
import { FLUX_KINDS, KIND_GROUPS, OVERVIEW_PAGE, PROVIDER } from './kinds';
import { sidebarNodes } from './sidebar';

const pages = contributionV1.pages as Record<string, { kind: string; resourceType?: string; definition?: { list?: { page: string } } }>;

test('the host admits the contribution', () => {
  expect(admit({ contributionV1 }, 'flux')).toMatchObject({ ok: true });
});

test('without a cluster the plugin opens on its clusters, which wait for no connection', () => {
  expect(pages[contributionV1.landing]).toMatchObject({ kind: 'custom', scope: 'plugin' });
});

test('a cluster opens on its Overview, a page of a connection', () => {
  expect(contributionV1.home).toBe(OVERVIEW_PAGE);
  expect(pages[OVERVIEW_PAGE]).toMatchObject({ kind: 'custom', scope: 'connection' });
});

test('every Flux kind has a list page and a detail page of its own type', () => {
  expect(FLUX_KINDS).toHaveLength(13);
  for (const kind of FLUX_KINDS) {
    expect(pages[kind.listPage]?.kind).toBe('filter-list');
    expect(pages[kind.detailPage]?.kind).toBe('detail');
    expect(pages[kind.listPage]?.resourceType).toBe(typeVisualKey(PROVIDER, kind.type));
    expect(pages[kind.detailPage]?.resourceType).toBe(typeVisualKey(PROVIDER, kind.type));
    expect(pages[kind.detailPage]?.definition?.list?.page).toBe(kind.listPage);
  }
});

test('the sidebar opens only pages the plugin has, once each', () => {
  const leaves: string[] = [];
  const walk = (nodes: ReadonlyArray<{ id: string; children?: readonly unknown[] }>): void => {
    for (const node of nodes) {
      if (node.children === undefined) leaves.push(node.id);
      else walk(node.children as typeof nodes);
    }
  };
  walk(sidebarNodes());
  expect(leaves).toEqual([OVERVIEW_PAGE, ...FLUX_KINDS.map((kind) => kind.listPage)]);
  for (const leaf of leaves) expect(pages[leaf]).toBeDefined();
});

test('the sidebar groups the kinds as Flux does, and lists only the kinds the cluster serves', () => {
  expect(sidebarNodes().slice(1).map((group) => group.label)).toEqual(KIND_GROUPS.map((group) => group.label));
  const served = new Set(['flux::v1::Kustomization', 'flux::v1::HelmRelease']);
  const nodes = sidebarNodes(served);
  expect(nodes.map((node) => node.label)).toEqual(['Overview', 'Deploy']);
  expect(nodes[1]?.children?.map((leaf) => leaf.label)).toEqual(['Kustomizations', 'HelmReleases']);
});

test('the palette opens a record on the detail page of its kind', () => {
  const target = contributionV1.palette.resourceTarget;
  expect(target({ provider: PROVIDER, type: 'flux::v1::Kustomization', id: 'apps/web' } as never)).toEqual({
    page: 'detail-kustomization',
    params: { namespace: 'apps', name: 'web' },
  });
  expect(target({ provider: 'kubernetes', type: 'flux::v1::Kustomization', id: 'apps/web' } as never)).toBeUndefined();
  expect(target({ provider: PROVIDER, type: 'flux::v1::Controller', id: 'flux-system/source-controller' } as never)).toBeUndefined();
});
