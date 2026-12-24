import { type ChildProcess, spawn } from 'node:child_process';
import { existsSync } from 'node:fs';
import { delimiter, join } from 'node:path';

const TAIL_LINES = 40;
const DEFAULT_TIMEOUT_MS = 10 * 60 * 1000;

let cachedBun: string | null = null;

/**
 * Where a real bun.exe may live on Windows, best first. PATH comes first so the CLI runs
 * the bun the user's shell runs: with two installs, a stale ~/.bun copy used to win and
 * fail preflight even though `bun --version` was new enough. The install dirs are only a
 * fallback for shells whose PATH has not picked them up yet.
 */
export function bunExeCandidates(env: NodeJS.ProcessEnv): string[] {
  const candidates: string[] = [];
  for (const dir of (env.PATH ?? '').split(delimiter)) {
    if (dir === '') continue;
    candidates.push(join(dir, 'bun.exe'));
    candidates.push(join(dir, 'node_modules', 'bun', 'bin', 'bun.exe'));
  }
  if (env.BUN_INSTALL) candidates.push(join(env.BUN_INSTALL, 'bin', 'bun.exe'));
  if (env.USERPROFILE) candidates.push(join(env.USERPROFILE, '.bun', 'bin', 'bun.exe'));
  return candidates;
}

/**
 * Locate a real bun.exe on Windows. spawn(shell:false) cannot run .cmd shims, and
 * npm-global installs (e.g. under nvm4w) put only bun.cmd on PATH — the actual exe
 * lives in the global node_modules next to the shim.
 */
function findBunExe(): string {
  if (process.platform !== 'win32') return 'bun';
  cachedBun ??= bunExeCandidates(process.env).find((c) => existsSync(c)) ?? 'bun';
  return cachedBun;
}

export interface ExecOptions {
  cwd: string;
  env?: Record<string, string>;
  /** Stream child output to the terminal instead of buffering it. */
  verbose?: boolean;
  timeoutMs?: number;
}

class ExecError extends Error {
  readonly command: string;
  readonly code: number | null;
  readonly tail: string[];

  constructor(command: string, code: number | null, tail: string[]) {
    super(`\`${command}\` exited with code ${String(code)}`);
    this.name = 'ExecError';
    this.command = command;
    this.code = code;
    this.tail = tail;
  }
}

// A Set, not a single slot: scaffolders (and the skills install) run concurrently, and
// Ctrl+C or a failed sibling must take every one of them down.
const active = new Set<ChildProcess>();

function killChild(child: ChildProcess): void {
  if (child.killed || child.exitCode !== null) return;
  if (process.platform === 'win32' && child.pid) {
    // taskkill /T takes the whole process tree down (scaffolders spawn their own children).
    spawn('taskkill', ['/PID', String(child.pid), '/T', '/F'], { shell: false, stdio: 'ignore' });
  } else if (child.pid) {
    // Kill the child's whole process group (it leads one, see `detached` in exec): a
    // scaffolder or bun install spawns children of its own. SIGKILL, like taskkill /F,
    // because the skills CLI ignores SIGTERM and SIGINT and finishes its git clone anyway
    // (measured with skills@1.10), and a killed run's output is discarded regardless.
    try {
      process.kill(-child.pid, 'SIGKILL');
    } catch {
      child.kill('SIGKILL');
    }
  }
}

/** Kill every running child. Called through `abortRun` when a run fails or is interrupted. */
export function killActiveChildren(): void {
  for (const child of active) killChild(child);
}

/**
 * Run a real executable (bun / bunx / git) with shell:false.
 * Never used for .cmd shims (npm/npx) — those break on Windows without a shell.
 */
export function exec(cmd: string, args: string[], opts: ExecOptions): Promise<{ stdout: string }> {
  // `bunx` is translated to `bun x` so only one binary ever needs resolving.
  if (cmd === 'bunx') {
    args = ['x', ...args];
    cmd = 'bun';
  }
  if (cmd === 'bun') cmd = findBunExe();
  return new Promise((resolvePromise, rejectPromise) => {
    const child = spawn(cmd, args, {
      cwd: opts.cwd,
      env: { ...process.env, ...opts.env },
      shell: false,
      windowsHide: true,
      // Unix: its own process group, so killChild reaches the whole tree. A terminal Ctrl+C
      // then no longer hits the children directly; the SIGINT handler kills them instead.
      detached: process.platform !== 'win32',
      stdio: opts.verbose ? ['ignore', 'inherit', 'inherit'] : ['ignore', 'pipe', 'pipe'],
    });
    active.add(child);

    const tail: string[] = [];
    let stdout = '';
    const pushTail = (chunk: Buffer): void => {
      for (const line of chunk.toString().split(/\r?\n/)) {
        if (line.trim() === '') continue;
        tail.push(line);
        if (tail.length > TAIL_LINES) tail.shift();
      }
    };
    child.stdout?.on('data', (chunk: Buffer) => {
      stdout += chunk.toString();
      pushTail(chunk);
    });
    child.stderr?.on('data', pushTail);

    const timeout = setTimeout(() => {
      pushTail(
        Buffer.from(
          `[timeout] no completion after ${String(opts.timeoutMs ?? DEFAULT_TIMEOUT_MS)}ms`,
        ),
      );
      killChild(child);
    }, opts.timeoutMs ?? DEFAULT_TIMEOUT_MS);

    const commandLine = `${cmd} ${args.join(' ')}`;
    child.once('error', (err) => {
      clearTimeout(timeout);
      active.delete(child);
      rejectPromise(new ExecError(`${commandLine} — ${err.message}`, null, tail));
    });
    child.once('close', (code) => {
      clearTimeout(timeout);
      active.delete(child);
      if (code === 0) resolvePromise({ stdout });
      else rejectPromise(new ExecError(commandLine, code, tail));
    });
  });
}
