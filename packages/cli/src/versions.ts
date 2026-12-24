// Devtool versions written into generated repos. Linting, formatting and staged-file
// handling are deliberately absent: Bun >= 1.5 ships `bun lint` / `bun fmt` (both with
// `--staged`), so oxlint, oxfmt and lint-staged would only duplicate the runtime.
export const GENERATED_DEV_DEPS: Record<string, string> = {
  knip: '^6.58.0',
  typescript: '^5.9.0',
};

export const GENERATED_GIT_DEV_DEPS: Record<string, string> = {
  husky: '^9.1.7',
};

/** First Bun with a built-in linter. Preflight and the generated `engines` both enforce it. */
export const BUN_MIN = '1.5.0';

/**
 * The Bun line generated CI and Docker images run. Formatter output is only stable within
 * a minor, so these track one minor instead of `latest`: otherwise a Bun release could turn
 * `format:check` red on an untouched repo.
 */
export const BUN_LINE = '1.5';
