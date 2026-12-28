import { clusterOverview } from '@omniviewdev/kubernetes-extension-points';
import { defineOffer, definePlugin, hostPoints, types } from '@omniviewdev/runtime/ui/extensions/v2';

// What this plugin adds to the Kubernetes plugin's cluster view. Flux has pages of its own, so it adds a way in and one line of the cluster overview, and no view: the "Flux" item of the status bar opens Flux's Overview for the
// cluster that is open, and the cluster overview says that Flux is installed.
const open = defineOffer(hostPoints.statusBar, {
  label: 'Flux',
  requests: ['connection'],
  when: { serves: types({ provider: 'kubernetes', type: 'k8s:kustomize.toolkit.fluxcd.io/*' }) },
  action: { kind: 'command' },
});
const cluster = defineOffer(clusterOverview, {
  label: 'Flux',
  requests: ['clusterCapabilities'],
  when: { facts: { clusterCapabilities: { includes: 'flux' } } },
});

export default definePlugin({ id: 'flux', offers: { open, cluster } });
