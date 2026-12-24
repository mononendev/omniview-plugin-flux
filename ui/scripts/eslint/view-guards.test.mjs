import assert from 'node:assert/strict';
import { it } from 'node:test';
import { fileURLToPath } from 'node:url';
import { ESLint } from 'eslint';

it('reports both regressions through the fast entry without project type information', async () => {
  const cwd = fileURLToPath(new URL('../../', import.meta.url));
  const lint = new ESLint({ cwd, overrideConfigFile: 'eslint.views.config.mjs' });
  const [result] = await lint.lintText(`import { useQuery } from '@tanstack/react-query';
    export function View({ id }: { id: string }) {
      const query = useQuery({ queryKey: [id] });
      if (query.isFetching) return null;
      return <select />;
    }`, { filePath: 'src/resources/Example.tsx' });
  assert.deepEqual(result.messages.map(message => message.ruleId), [
    'plugin-view/no-background-fetch-content-reset', 'plugin-view/no-native-select-in-plugin-views',
  ]);
});
