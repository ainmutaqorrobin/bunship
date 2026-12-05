// Package versions holds the devtool versions written into generated repos, so they are
// bumped in one place rather than scattered across steps.
package versions

// KV is one ordered name → version pair.
type KV struct{ Name, Version string }

// GeneratedDevDeps are the root devDependencies every generated repo gets.
// oxfmt is EXACT-pinned: it is beta, and formatting churn between versions would break
// `format:check` on untouched repos. Bump = `bun update oxfmt && bun run format`.
var GeneratedDevDeps = []KV{
	{"knip", "^6.27.0"},
	{"oxfmt", "0.59.0"},
	{"oxlint", "^1.74.0"},
	{"typescript", "^5.9.0"},
}

// GeneratedGitDevDeps are added only when git (and so husky) is on.
var GeneratedGitDevDeps = []KV{
	{"husky", "^9.1.7"},
	{"lint-staged", "^17.0.0"},
}

// BunEngines pins generated repos out of Bun 1.4, a full Rust rewrite still in canary.
const BunEngines = ">=1.3.0 <1.4.0"
