import type { IconName, KindTileTone } from '@omniviewdev/kit';

/** What the plugin is called in the window, on its rail entry and in the tabs of its pages. */
export const PLUGIN_NAME = 'Flux';

/** The tile of the plugin's pages: the glyph of its rail entry, in its accent. */
export const TILE = { icon: 'git-branch', tone: 'blue' } as const satisfies { readonly icon: IconName; readonly tone: KindTileTone };
