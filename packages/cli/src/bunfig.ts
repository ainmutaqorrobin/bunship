/** `[lint]` settings for the generated bunfig.toml, aggregated from the adapters. */
export interface LintConfig {
  rules: Record<string, unknown>;
  overrides: Array<{ files: string[]; rules: Record<string, unknown> }>;
  ignorePatterns: string[];
}

/**
 * One-line TOML value. Covers only what lint config needs (strings, booleans, numbers,
 * arrays, nested options), because this package ships no TOML library. JSON string
 * escapes are a subset of TOML's basic-string escapes, so JSON.stringify is safe here.
 */
function tomlValue(value: unknown): string {
  if (Array.isArray(value)) return `[${value.map(tomlValue).join(', ')}]`;
  if (value !== null && typeof value === 'object') {
    const pairs = Object.entries(value).map(([k, v]) => `${JSON.stringify(k)} = ${tomlValue(v)}`);
    return pairs.length > 0 ? `{ ${pairs.join(', ')} }` : '{}';
  }
  if (typeof value === 'string' || typeof value === 'boolean' || typeof value === 'number') {
    return JSON.stringify(value);
  }
  throw new TypeError(`bunfig.toml cannot represent ${String(value)}`);
}

/**
 * The generated bunfig.toml. Written twice: `tooling` needs `[install]` on disk before
 * `bun install`, and `configs` adds `[lint]` once it knows which skills landed.
 */
export function renderBunfig(linker: 'isolated' | 'hoisted', lint?: LintConfig): string {
  const lines: string[] = [];
  if (linker === 'hoisted') {
    lines.push(
      '[install]',
      '# Framework toolchains (Turbopack, Metro) still assume a flat node_modules,',
      "# so we opt out of Bun's isolated-linker default for new workspaces.",
      'linker = "hoisted"',
    );
  }
  if (lint) {
    lines.push(
      '',
      "# `bun lint`: Bun's default rules plus the categories below. React, Next.js and a11y",
      '# rules switch on by themselves for apps whose package.json lists the framework.',
      '[lint]',
      '# The categories include rules that need types, and official templates do not pass',
      '# those. Set this to true once the code is yours and you want the stricter pass.',
      'typeAware = false',
      `ignorePatterns = ${tomlValue(lint.ignorePatterns)}`,
      '',
      '[lint.categories]',
      'correctness = "error"',
      'suspicious = "warn"',
    );
    const rules = Object.entries(lint.rules);
    if (rules.length > 0) {
      lines.push('', '[lint.rules]');
      for (const [name, setting] of rules) {
        lines.push(`${JSON.stringify(name)} = ${tomlValue(setting)}`);
      }
    }
    for (const o of lint.overrides) {
      lines.push(
        '',
        '[[lint.overrides]]',
        `files = ${tomlValue(o.files)}`,
        `rules = ${tomlValue(o.rules)}`,
      );
    }
  }
  return lines.join('\n').trimStart();
}
