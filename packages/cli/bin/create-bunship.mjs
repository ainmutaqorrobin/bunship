#!/usr/bin/env node
// Launcher for the native create-bunship binary (written in Go).
//
// npm cannot pick a binary per platform by itself, so the binaries ship as one package per
// platform (create-bunship-<os>-<arch>, declared as optionalDependencies with os/cpu
// fields so a package manager fetches only the matching one), and this file finds it.
// It is the same pattern esbuild and oxlint use. The usual postinstall trick that swaps
// this launcher for the binary is deliberately absent: `bunx` / `bun create` skip
// lifecycle scripts of untrusted packages, so it would never run for most users.
//
// Kept to plain node APIs: it runs under whatever node (or bun) launched it.
import { spawn } from 'node:child_process';
import { existsSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const require = createRequire(import.meta.url);
const exe = process.platform === 'win32' ? 'create-bunship.exe' : 'create-bunship';
const platformPkg = `create-bunship-${process.platform}-${process.arch}`;

function findBinary() {
  // A checkout of the repo: `bun run build` puts the host binary in dist/. Checked first so
  // a stray installed platform package can never shadow the binary under development; the
  // published package ships only bin/, so this never matches for users.
  const local = join(dirname(fileURLToPath(import.meta.url)), '..', 'dist', exe);
  if (existsSync(local)) return local;
  try {
    return require.resolve(`${platformPkg}/bin/${exe}`);
  } catch {
    return null;
  }
}

const binary = findBinary();
if (binary === null) {
  process.stderr.write(
    `create-bunship: no binary for ${process.platform}-${process.arch}.\n` +
      `The optional dependency ${platformPkg} was not installed. Reinstall without ` +
      `--no-optional / --omit=optional, or report the platform at ` +
      `https://github.com/ainmutaqorrobin/bunship/issues\n`,
  );
  process.exit(1);
}

const child = spawn(binary, process.argv.slice(2), { stdio: 'inherit', windowsHide: false });

// Ctrl+C reaches the binary directly (same terminal process group) and it cleans up and
// exits 130 itself; this process must outlive it to pass that code on, so it ignores the
// terminal's signals and only forwards ones aimed at it alone.
for (const signal of /** @type {const} */ (['SIGINT', 'SIGTERM', 'SIGHUP'])) {
  process.on(signal, () => {
    if (signal !== 'SIGINT') child.kill(signal);
  });
}

child.on('error', (err) => {
  process.stderr.write(`create-bunship: could not start ${binary}: ${err.message}\n`);
  process.exit(1);
});
child.on('exit', (code, signal) => {
  process.exit(code ?? (signal === 'SIGINT' ? 130 : 1));
});
