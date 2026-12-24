import { describe, expect, test } from 'bun:test';
import { delimiter, join } from 'node:path';

import { bunExeCandidates } from '../../src/exec';

describe('bunExeCandidates', () => {
  test('PATH wins over the install dirs, so a stale ~/.bun copy is never preferred', () => {
    expect(
      bunExeCandidates({
        PATH: ['npm-global', '', 'other'].join(delimiter),
        BUN_INSTALL: 'install',
        USERPROFILE: 'home',
      }),
    ).toEqual([
      join('npm-global', 'bun.exe'),
      join('npm-global', 'node_modules', 'bun', 'bin', 'bun.exe'),
      join('other', 'bun.exe'),
      join('other', 'node_modules', 'bun', 'bin', 'bun.exe'),
      join('install', 'bin', 'bun.exe'),
      join('home', '.bun', 'bin', 'bun.exe'),
    ]);
  });
});
