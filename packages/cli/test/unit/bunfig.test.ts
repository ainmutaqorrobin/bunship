import { describe, expect, test } from 'bun:test';

import { renderBunfig } from '../../src/bunfig';

describe('renderBunfig', () => {
  test('without lint config, only pins the linker', () => {
    expect(Bun.TOML.parse(renderBunfig('hoisted'))).toEqual({ install: { linker: 'hoisted' } });
  });

  test('lint rules, options and overrides survive the round trip', () => {
    const rules = {
      'import/no-unassigned-import': 'off',
      '@typescript-eslint/no-extraneous-class': ['error', { allowWithDecorator: true }],
    };
    const overrides = [
      { files: ['apps/api/**/*.ts'], rules: { 'no-unused-vars': ['error', { args: 'none' }] } },
      { files: ['a "quoted" \\ path'], rules: { 'no-console': 'off' } },
    ];
    const parsed = Bun.TOML.parse(
      renderBunfig('hoisted', { rules, overrides, ignorePatterns: ['.claude/skills/'] }),
    ) as { install: unknown; lint: Record<string, unknown> };

    expect(parsed.install).toEqual({ linker: 'hoisted' });
    expect(parsed.lint).toEqual({
      typeAware: false,
      ignorePatterns: ['.claude/skills/'],
      categories: { correctness: 'error', suspicious: 'warn' },
      rules,
      overrides,
    });
  });
});
