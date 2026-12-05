/**
 * Build the Go binary.
 *
 *   bun scripts/build.ts          # host binary → dist/create-bunship[.exe], then --selftest
 *   bun scripts/build.ts --all    # every release target → npm/<pkg>/bin/, with package.json
 *   bun scripts/build.ts --all --pin   # also pin them as optionalDependencies (release CI only)
 *
 * The version comes from package.json and is stamped in with -ldflags, so the binary,
 * the npm packages and the release tag can never disagree. --all is what the release
 * workflow publishes: one npm package per platform (create-bunship-<os>-<arch>), each
 * with os/cpu fields so a package manager only downloads the one that matches.
 *
 * --pin writes those packages into package.json as exact optionalDependencies, right
 * before publishing. They are deliberately absent from the committed package.json: in the
 * workspace, `bun install` would otherwise fetch last release's binaries, and a version
 * that is not on npm yet would break installs between the bump and the publish.
 */
import { spawnSync } from 'node:child_process';
import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';

const PKG_DIR = dirname(import.meta.dir);
const pkg = JSON.parse(readFileSync(join(PKG_DIR, 'package.json'), 'utf8')) as {
  version: string;
  license: string;
  repository: unknown;
  homepage: string;
};

/** Release targets: node's process.platform/arch names → Go's GOOS/GOARCH. */
export const TARGETS = [
  { os: 'darwin', cpu: 'arm64', goos: 'darwin', goarch: 'arm64' },
  { os: 'darwin', cpu: 'x64', goos: 'darwin', goarch: 'amd64' },
  { os: 'linux', cpu: 'arm64', goos: 'linux', goarch: 'arm64' },
  { os: 'linux', cpu: 'x64', goos: 'linux', goarch: 'amd64' },
  { os: 'win32', cpu: 'arm64', goos: 'windows', goarch: 'arm64' },
  { os: 'win32', cpu: 'x64', goos: 'windows', goarch: 'amd64' },
] as const;

function goBuild(out: string, env: Record<string, string>): void {
  const res = spawnSync(
    'go',
    [
      'build',
      '-trimpath',
      '-ldflags',
      `-s -w -X main.version=${pkg.version}`,
      '-o',
      out,
      './cmd/create-bunship',
    ],
    // CGO off: a static binary that runs on any glibc/musl, and cross-compiles without a C
    // toolchain for the target.
    { cwd: PKG_DIR, stdio: 'inherit', env: { ...process.env, CGO_ENABLED: '0', ...env } },
  );
  if (res.status !== 0) process.exit(res.status ?? 1);
}

if (process.argv.includes('--all')) {
  const npmDir = join(PKG_DIR, 'npm');
  rmSync(npmDir, { recursive: true, force: true });
  for (const t of TARGETS) {
    const name = `create-bunship-${t.os}-${t.cpu}`;
    const dir = join(npmDir, name);
    const exe = t.os === 'win32' ? 'create-bunship.exe' : 'create-bunship';
    mkdirSync(join(dir, 'bin'), { recursive: true });
    goBuild(join(dir, 'bin', exe), { GOOS: t.goos, GOARCH: t.goarch });
    const manifest = {
      name,
      version: pkg.version,
      description: `The ${t.os}-${t.cpu} binary for create-bunship.`,
      license: pkg.license,
      repository: pkg.repository,
      homepage: pkg.homepage,
      os: [t.os],
      cpu: [t.cpu],
      files: ['bin'],
      preferUnplugged: true,
    };
    writeFileSync(join(dir, 'package.json'), `${JSON.stringify(manifest, null, 2)}\n`);
    console.log(`built ${name}`);
  }
  if (process.argv.includes('--pin')) {
    const pkgPath = join(PKG_DIR, 'package.json');
    const full = JSON.parse(readFileSync(pkgPath, 'utf8')) as Record<string, unknown>;
    full['optionalDependencies'] = Object.fromEntries(
      TARGETS.map((t) => [`create-bunship-${t.os}-${t.cpu}`, pkg.version]),
    );
    writeFileSync(pkgPath, `${JSON.stringify(full, null, 2)}\n`);
    console.log(`pinned ${String(TARGETS.length)} optionalDependencies at ${pkg.version}`);
  }
} else {
  const exe = process.platform === 'win32' ? 'create-bunship.exe' : 'create-bunship';
  const out = join(PKG_DIR, 'dist', exe);
  goBuild(out, {});
  const res = spawnSync(out, ['--selftest'], { stdio: 'inherit' });
  if (res.status !== 0) process.exit(res.status ?? 1);
}
