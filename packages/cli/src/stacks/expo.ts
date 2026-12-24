import { join } from 'node:path';

import { exec } from '../exec';
import { writeFileLf } from '../fsx';
import { resolvePin } from './shared';
import type { StackAdapter } from './types';

const PIN = 'create-expo-app@5';

const CSS_SHIM = `// The Expo template imports CSS (web support); plain \`tsc --noEmit\` needs these shims.
declare module '*.module.css' {
  const styles: Record<string, string>;
  export default styles;
}
declare module '*.css';
`;

export const expo: StackAdapter = {
  id: 'expo',
  kind: 'mobile',
  label: 'Expo',
  dirName: 'mobile',
  devPort: 8081,
  scaffolderPin: PIN,
  async scaffold(ctx) {
    // NOTE: create-expo-app has no skip-git flag; the universal cleanup deletes the
    // nested .git it always creates.
    await exec(
      'bunx',
      [
        resolvePin(PIN),
        'mobile',
        '--template',
        'default',
        '--yes',
        '--no-install',
        '--no-agents-md',
      ],
      { cwd: join(ctx.root, 'apps'), verbose: ctx.verbose },
    );
  },
  async postProcess(ctx) {
    await writeFileLf(join(ctx.appDir, 'css.d.ts'), CSS_SHIM);
  },
  scripts: {
    dev: 'expo start',
    build: 'expo export --platform web',
    typecheck: 'tsc --noEmit',
  },
  skills: [
    {
      source: 'expo/skills',
      name: 'expo-project-structure',
      by: 'Expo',
      about: 'Folder layout for an Expo app: `src/`, routes-only `app/`, where shared code lives.',
    },
    {
      source: 'expo/skills',
      name: 'expo-router',
      by: 'Expo',
      about: 'Expo Router navigation: file-based routes, links, native stacks, modals, sheets.',
    },
    {
      source: 'expo/skills',
      name: 'expo-native-ui',
      by: 'Expo',
      about:
        'Native-feeling screens: semantic colours, controls, icons, media, platform conventions.',
    },
    {
      source: 'expo/skills',
      name: 'expo-data-fetching',
      by: 'Expo',
      about: 'API calls, React Query/SWR, caching, offline support and route data loaders.',
    },
  ],
  tooling: {
    lintRules: {
      'react/react-in-jsx-scope': 'off',
      'import/no-unassigned-import': 'off',
    },
    lintOverrides: [
      {
        // The upstream template forwards props selectively (unused destructured params).
        files: ['apps/mobile/**/*.{ts,tsx}'],
        rules: { 'no-unused-vars': ['error', { args: 'none' }] },
      },
    ],
    // The Expo template ignores these itself, but `bun fmt` reads only the root .gitignore
    // when a .prettierrc is present, and prebuild's native projects are generated code.
    gitignore: ['.expo/', 'expo-env.d.ts', '/apps/mobile/ios/', '/apps/mobile/android/'],
    hoistedLinker: true,
    knipWorkspace: {
      // Template deps referenced from native config / kept for parity with upstream,
      // plus expo-updates which app.json mentions without listing as a dependency.
      ignoreDependencies: ['expo-glass-effect', 'expo-status-bar', 'expo-updates'],
    },
  },
  // No container — mobile apps ship via EAS, not the VPS pipeline.
};
