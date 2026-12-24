/**
 * Benchmark create-bunship builds against each other with hyperfine.
 *
 * From the repo root (hyperfine must be on PATH):
 *   bun run bench                                   # latest npm release vs this checkout's dist/
 *   bun run bench -- --variant v1.0.0=npm:create-bunship@1.0.0 --variant dev='node packages/cli/dist/index.mjs'
 *   bun run bench -- --variant other='node /path/to/dist/index.mjs' --only startup,offline-core
 *
 * A variant is `name=<command>` (run as-is, split on spaces) or `name=npm:<spec>`, which
 * installs that published version into a temp dir and runs its bin under node — exactly
 * what `npx` would run, minus npx's own resolution time.
 *
 * Every scenario runs against a warm bun/npm cache: it measures the CLI and the tools it
 * drives, not network bandwidth. Results land in bench/results/<date>T<time>-<os>-<arch>.{json,md}.
 * POSIX only (hyperfine --prepare uses rm -rf).
 */
import { spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { cpus, platform, arch, tmpdir } from 'node:os';
import { dirname, join } from 'node:path';

const PKG_DIR = dirname(import.meta.dir);
const RESULTS_DIR = join(PKG_DIR, 'bench', 'results');

interface Scenario {
  id: string;
  about: string;
  /** `{dir}` is replaced with a fresh target directory. */
  args: string[];
  runs: number;
  warmup: number;
}

const SCENARIOS: Scenario[] = [
  {
    id: 'startup',
    about: '`--version`: process start-up only',
    args: ['--version'],
    runs: 30,
    warmup: 3,
  },
  {
    id: 'offline-core',
    about: 'Express, no agents/skills/install/git: the CLI’s own work (templates, configs)',
    args: [
      '{dir}',
      '--api',
      'express',
      '--agents',
      'none',
      '--skills',
      'none',
      '--no-install',
      '--no-git',
      '--json',
    ],
    runs: 20,
    warmup: 2,
  },
  {
    id: 'offline-full',
    about: 'Express + Docker + CI/CD + Claude hooks, with git and `bun install`',
    args: [
      '{dir}',
      '--api',
      'express',
      '--docker',
      '--cicd',
      '--agents',
      'claude',
      '--skills',
      'none',
      '--json',
    ],
    runs: 10,
    warmup: 1,
  },
  {
    id: 'default',
    about: '`--yes`: Next.js + NestJS + Docker + CI/CD + Claude hooks + stack skills',
    args: ['{dir}', '--yes', '--json'],
    runs: 10,
    warmup: 1,
  },
  {
    id: 'nightly',
    about: 'Next.js + NestJS + Docker + CI/CD, 2 agents, 3 skill packs (the nightly CI combo)',
    args: [
      '{dir}',
      '--web',
      'next',
      '--api',
      'nest',
      '--docker',
      '--cicd',
      '--agents',
      'claude,cursor',
      '--skills',
      'stack,web-design,frontend-design',
      '--json',
    ],
    runs: 10,
    warmup: 1,
  },
];

interface Variant {
  name: string;
  /** Executable first, then its leading arguments. */
  command: [string, ...string[]];
}

function capture(cmd: string, args: string[], cwd?: string): string {
  const res = spawnSync(cmd, args, { cwd, encoding: 'utf8' });
  if (res.status !== 0) {
    throw new Error(`${cmd} ${args.join(' ')} failed:\n${res.stderr}`);
  }
  return res.stdout.trim();
}

/** `npm:<spec>` → install into a temp dir, then run its bin entry under node. */
function installPublished(spec: string): [string, ...string[]] {
  const dir = mkdtempSync(join(tmpdir(), 'bunship-bench-'));
  capture('npm', ['init', '-y'], dir);
  capture('npm', ['install', '--no-audit', '--no-fund', spec], dir);
  const name = spec.startsWith('@')
    ? `@${spec.slice(1).split('@')[0] ?? ''}`
    : (spec.split('@')[0] ?? spec);
  const pkgDir = join(dir, 'node_modules', name);
  const pkg = JSON.parse(readFileSync(join(pkgDir, 'package.json'), 'utf8')) as {
    bin: Record<string, string>;
  };
  const entry = Object.values(pkg.bin)[0];
  if (entry === undefined) throw new Error(`${spec} declares no bin`);
  return ['node', join(pkgDir, entry)];
}

function parseArgs(argv: string[]): { variants: Variant[]; only: Set<string> | null } {
  const variants: Variant[] = [];
  let only: Set<string> | null = null;
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i] ?? '';
    if (arg === '--variant') {
      const value = argv[++i] ?? '';
      const eq = value.indexOf('=');
      if (eq < 1) throw new Error(`--variant expects name=<command>, got "${value}"`);
      const name = value.slice(0, eq);
      const rest = value.slice(eq + 1);
      const [exe, ...leading] = rest.startsWith('npm:')
        ? installPublished(rest.slice(4))
        : rest.split(' ').filter((s) => s !== '');
      if (exe === undefined) throw new Error(`--variant ${name} has an empty command`);
      variants.push({ name, command: [exe, ...leading] });
    } else if (arg === '--only') {
      only = new Set((argv[++i] ?? '').split(','));
    } else {
      throw new Error(`unknown argument ${arg}`);
    }
  }
  if (variants.length === 0) {
    // What users get from npx today vs this checkout (`bun run build` first).
    variants.push({ name: 'latest', command: installPublished('create-bunship@latest') });
    variants.push({ name: 'checkout', command: ['node', join(PKG_DIR, 'dist', 'index.mjs')] });
  }
  return { variants, only };
}

interface Stats {
  mean: number;
  median: number;
  stddev: number;
  min: number;
  max: number;
  runs: number;
  /** Peak resident memory of the measured process itself (not its children), MiB. */
  peakMemMiB: number | null;
}

interface Metric {
  mean: number;
  median: number;
  stddev: number | null;
  min: number;
  max: number;
  count: number;
}

/** hyperfine 2.x export; 1.x put the wall-clock metric's fields on the result itself. */
interface HyperfineResult {
  command: string;
  summary?: { time_wall_clock: Metric; memory_peak_resident?: Metric };
  mean?: number;
  median?: number;
  stddev?: number | null;
  min?: number;
  max?: number;
  times?: number[];
}

function toStats(r: HyperfineResult): Stats {
  const wall = r.summary?.time_wall_clock;
  if (wall) {
    const mem = r.summary?.memory_peak_resident;
    return {
      mean: wall.mean,
      median: wall.median,
      stddev: wall.stddev ?? 0,
      min: wall.min,
      max: wall.max,
      runs: wall.count,
      peakMemMiB: mem ? mem.median / 1024 / 1024 : null,
    };
  }
  return {
    mean: r.mean ?? 0,
    median: r.median ?? 0,
    stddev: r.stddev ?? 0,
    min: r.min ?? 0,
    max: r.max ?? 0,
    runs: r.times?.length ?? 0,
    peakMemMiB: null,
  };
}

/** One extra run per variant with --json, to read the manifest's per-step timings. */
function stepTimings(v: Variant, s: Scenario, dir: string): unknown {
  if (!s.args.includes('--json')) return null;
  rmSync(dir, { recursive: true, force: true });
  const args = s.args.map((a) => (a === '{dir}' ? dir : a));
  const res = spawnSync(v.command[0], [...v.command.slice(1), ...args], { encoding: 'utf8' });
  rmSync(dir, { recursive: true, force: true });
  try {
    return (JSON.parse(res.stdout) as { timings?: unknown }).timings ?? null;
  } catch {
    return null;
  }
}

function fmt(seconds: number): string {
  return seconds < 1 ? `${(seconds * 1000).toFixed(0)} ms` : `${seconds.toFixed(2)} s`;
}

function main(): void {
  const { variants, only } = parseArgs(process.argv.slice(2));
  const work = mkdtempSync(join(tmpdir(), 'bunship-bench-run-'));
  const dir = join(work, 'demo');
  const results: Array<{
    scenario: Scenario;
    stats: Record<string, Stats>;
    timings: Record<string, unknown>;
  }> = [];

  for (const s of SCENARIOS) {
    if (only && !only.has(s.id)) continue;
    console.log(`\n## ${s.id} — ${s.about}`);
    const out = join(work, `${s.id}.json`);
    const hfArgs = ['-N', '--runs', String(s.runs), '--warmup', String(s.warmup)];
    hfArgs.push('--export-json', out);
    if (s.args.includes('{dir}')) hfArgs.push('--prepare', `rm -rf ${dir}`);
    for (const v of variants) {
      const args = s.args.map((a) => (a === '{dir}' ? dir : a));
      hfArgs.push('-n', v.name, [...v.command, ...args].join(' '));
    }
    const res = spawnSync('hyperfine', hfArgs, { stdio: 'inherit' });
    if (res.status !== 0) throw new Error(`hyperfine failed for ${s.id}`);
    const parsed = JSON.parse(readFileSync(out, 'utf8')) as { results: HyperfineResult[] };
    const stats: Record<string, Stats> = {};
    parsed.results.forEach((r, i) => {
      const v = variants[i];
      if (v === undefined) return;
      stats[v.name] = toStats(r);
    });
    const timings: Record<string, unknown> = {};
    for (const v of variants) timings[v.name] = stepTimings(v, s, dir);
    results.push({ scenario: s, stats, timings });
  }

  const env = {
    date: new Date().toISOString(),
    os: `${platform()} ${capture('uname', ['-r'])}`,
    arch: arch(),
    cpu: cpus()[0]?.model ?? 'unknown',
    cores: cpus().length,
    // The node on PATH, which runs the JS variants; process.versions.node is bun's compat value.
    node: capture('node', ['--version']).replace(/^v/, ''),
    bun: capture('bun', ['--version']),
    hyperfine: capture('hyperfine', ['--version']),
    variants: variants.map((v) => ({ name: v.name, command: v.command.join(' ') })),
  };

  const base = variants[0]?.name ?? '';
  const lines = [
    `# create-bunship benchmark — ${env.date.slice(0, 10)}`,
    '',
    `${env.cpu} (${String(env.cores)} cores), ${env.os}, node ${env.node}, bun ${env.bun}, ${env.hyperfine}.`,
    'Warm bun/npm cache. Median wall-clock; ± is the standard deviation.',
    '',
    `| Scenario | ${variants.map((v) => v.name).join(' | ')} |`,
    `| --- | ${variants.map(() => '---:').join(' | ')} |`,
  ];
  for (const r of results) {
    const cells = variants.map((v) => {
      const st = r.stats[v.name];
      const ref = r.stats[base];
      if (st === undefined || ref === undefined) return 'n/a';
      const speedup = v.name === base ? '' : ` (${(ref.median / st.median).toFixed(2)}×)`;
      return `${fmt(st.median)} ± ${fmt(st.stddev)}${speedup}`;
    });
    lines.push(`| ${r.scenario.id} | ${cells.join(' | ')} |`);
  }
  lines.push('', `Speed-ups are relative to \`${base}\`.`, '');
  const startup = results.find((r) => r.scenario.id === 'startup');
  if (startup) {
    const mem = variants
      .map((v) => {
        const m = startup.stats[v.name]?.peakMemMiB;
        return m === null || m === undefined ? null : `${v.name} ${m.toFixed(1)} MiB`;
      })
      .filter((x) => x !== null);
    if (mem.length > 0) lines.push(`Peak memory at start-up: ${mem.join(', ')}.`, '');
  }
  for (const r of results) lines.push(`- **${r.scenario.id}**: ${r.scenario.about}`);

  mkdirSync(RESULTS_DIR, { recursive: true });
  // Minute-stamped: a quick --only run must never overwrite a full one.
  const stamp = env.date.slice(0, 16).replace(':', '');
  const stem = join(RESULTS_DIR, `${stamp}-${platform()}-${arch()}`);
  writeFileSync(`${stem}.json`, `${JSON.stringify({ env, results }, null, 2)}\n`);
  writeFileSync(`${stem}.md`, `${lines.join('\n')}\n`);
  // The results are committed, so they must pass the repo's own `bun fmt --check`.
  spawnSync('bun', ['fmt', '--no-script', `${stem}.json`, `${stem}.md`], { stdio: 'ignore' });
  rmSync(work, { recursive: true, force: true });
  console.log(`\n${lines.join('\n')}\n\nWrote ${stem}.json and ${stem}.md`);
}

main();
