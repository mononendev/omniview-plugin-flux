import { expect, test } from 'vitest';

import type { FluxObject } from '../flux';
import { overviewSections } from './sections';

const status = { kind: 'status', label: 'Failed', role: 'error' } as const;
const ids = (object: FluxObject) => overviewSections(object, status).map((section) => section.id);

test('every object has a status block, its conditions and its labels', () => {
  const sections = overviewSections(
    { kind: 'Alert', metadata: { namespace: 'a', name: 'x', labels: { team: 'ops' } }, status: { conditions: [{ type: 'Ready', status: 'True' }] } },
    status,
  );
  expect(sections.map((section) => section.id)).toEqual(['status', 'alert', 'conditions', 'labels']);
});

test('a Kustomization links its source and its dependencies to their Flux pages', () => {
  const sections = overviewSections(
    {
      kind: 'Kustomization',
      metadata: { namespace: 'apps', name: 'web' },
      spec: { path: './deploy', sourceRef: { kind: 'GitRepository', name: 'repo', namespace: 'sources' }, dependsOn: [{ name: 'infra' }], prune: true },
    },
    status,
  );
  const source = sections.find((section) => section.id === 'source');
  expect(source?.kind === 'kv' && source.rows.find((row) => row.label === 'Source')?.cell).toEqual({
    kind: 'ref',
    text: 'GitRepository/repo (sources)',
    to: { page: 'detail-gitrepository', params: { namespace: 'sources', name: 'repo' } },
  });
  const depends = sections.find((section) => section.id === 'depends-on');
  expect(depends?.kind === 'list' && depends.rows[0]?.title).toEqual({
    kind: 'ref',
    text: 'Kustomization/infra',
    to: { page: 'detail-kustomization', params: { namespace: 'apps', name: 'infra' } },
  });
});

test('a secret is text, since Flux has no page for it', () => {
  const sections = overviewSections({ kind: 'GitRepository', metadata: { namespace: 'a', name: 'g' }, spec: { url: 'https://example.test/r.git', secretRef: { name: 'creds' } } }, status);
  const repository = sections.find((section) => section.id === 'repository');
  expect(repository?.kind === 'kv' && repository.rows.find((row) => row.label === 'Secret')?.cell).toEqual({ kind: 'text', text: 'creds' });
});

test('an OCI HelmRepository has no artifact to show', () => {
  expect(ids({ kind: 'HelmRepository', metadata: { name: 'r' }, spec: { type: 'oci', url: 'oci://example.test/charts' } })).not.toContain('artifact');
  expect(ids({ kind: 'HelmRepository', metadata: { name: 'r' }, spec: { type: 'default', url: 'https://example.test' }, status: { artifact: { revision: 'sha256:abcdef0123456789' } } })).toContain('artifact');
});

test('a kind with nothing to say beyond its status draws only the status', () => {
  expect(ids({ kind: 'Bucket', metadata: { name: 'b' } })).toEqual(['status']);
});
