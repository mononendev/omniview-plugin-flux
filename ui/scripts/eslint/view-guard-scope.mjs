// The files the shared plugin view rules (`viewGuards` of `@omniviewdev/vite-plugin/eslint`) hold: every page and part of the plugin, not its tests.
export const viewGuardScope = {
  files: ["src/**/*.{ts,tsx}"],
  ignores: ["src/**/*.test.{ts,tsx}", "src/**/testing.ts", "src/test-setup.ts"],
};
