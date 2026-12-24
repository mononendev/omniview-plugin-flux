import { clusterOverview } from '@omniviewdev/kubernetes-extension-points';
import { hostPoints } from '@omniviewdev/runtime/ui/extensions/v2';
import { expect, test } from 'vitest';

import plugin from './extension.js';

// Both offers are drawn only where Flux is: the status bar item where the cluster serves Flux's Kustomization type, the cluster overview line where the cluster says it has Flux.
test('the offers are placed where Flux is', () => {
  expect(plugin.offers.open.targets.map((target) => target.point)).toEqual([hostPoints.statusBar]);
  expect(plugin.offers.open.targets[0]?.when).toEqual([{ serves: { provider: 'kubernetes', type: 'k8s:kustomize.toolkit.fluxcd.io/*' } }]);
  expect(plugin.offers.cluster.targets).toEqual([{ point: clusterOverview, when: [{ field: 'clusterCapabilities', includes: 'flux' }] }]);
});

test('the status bar item carries a command', () => {
  expect(plugin.offers.open.action).toEqual({ kind: 'command' });
});
