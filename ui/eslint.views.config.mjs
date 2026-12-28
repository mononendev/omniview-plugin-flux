import tseslint from "typescript-eslint";
import { viewGuards } from "@omniviewdev/vite-plugin/eslint";
import { viewGuardScope } from "./scripts/eslint/view-guard-scope.mjs";

// The host's shared rules for a plugin's views (`viewGuards`: no content reset on a background fetch, no native select), as the Kubernetes plugin runs them: the parser alone, without initializing the
// TypeScript project or the React Compiler, so the check is fast enough to run in every build (`pnpm run lint:views`).
export default [{ ...viewGuards(viewGuardScope), languageOptions: { parser: tseslint.parser } }];
