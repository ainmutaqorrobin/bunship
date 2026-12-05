package steps

import (
	"context"
	"math"
	"strconv"
	"strings"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/errs"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/proc"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/stacks"
)

// Preflight checks the target directory and the toolchain (bun, node, git) before any
// slow work starts.
var Preflight = Step{
	ID:      "preflight",
	Title:   "Preflight checks",
	Enabled: always,
	Run:     runPreflight,
}

func runPreflight(ctx context.Context, rc *RunContext, task report.Task) error {
	cfg := rc.Cfg

	// Inspect the target dir FIRST so the on-error cleanup policy is always accurate.
	task.Update("target directory")
	state := fsx.StateOf(cfg.TargetDir)
	if state == fsx.DirNonEmpty && !cfg.Force {
		return errs.Usage("Target directory is not empty: %s (use --force to scaffold anyway).", cfg.TargetDir)
	}
	rc.CreatedTargetDir = state == fsx.DirMissing

	task.Update("bun")
	out, err := proc.Run(ctx, "bun", []string{"--version"}, proc.Options{})
	if err != nil {
		return &errs.ScaffoldError{
			Message: "bun was not found on PATH.",
			Step:    "preflight",
			Hint:    "Install Bun 1.3+: https://bun.com/docs/installation",
		}
	}
	bunVersion := strings.TrimSpace(out)
	if major, minor := majorMinor(bunVersion); major < 1 || (major == 1 && minor < 3) {
		return &errs.ScaffoldError{
			Message: "bun " + bunVersion + " is too old — this generator needs >= 1.3.",
			Step:    "preflight",
			Hint:    "Upgrade with `bun upgrade`.",
		}
	}

	// Framework CLIs (nuxt, next, vite, nest) and the skills CLI run under `node` via
	// their bin shebang, so the node on PATH — not bun — decides whether the generated
	// repo can build. Checked here so an unsupported Node fails in a second, rather than
	// surfacing as an upstream stack trace after a multi-minute install.
	//
	// A MISSING node is only fatal for stacks that declare a floor: `bun run` aliases
	// `node` to bun when none is on PATH, so stacks without a floor still run on Bun-only
	// machines. An OLD node is always fatal, because its presence switches that alias off.
	floor := stacks.FloorFor(cfg)
	task.Update("node")
	out, err = proc.Run(ctx, "node", []string{"--version"}, proc.Options{})
	if err != nil {
		if bound := stacks.NodeBoundStack(cfg); bound != "" {
			return &errs.ScaffoldError{
				Message: "node was not found on PATH, but " + bound + " runs its CLI under node, not bun.",
				Step:    "preflight",
				Hint:    "Install Node >= " + floor.Min + ": https://nodejs.org",
			}
		}
	} else if nodeVersion := strings.TrimPrefix(strings.TrimSpace(out), "v"); !stacks.MeetsMinVersion(nodeVersion, floor.Min) {
		lowerStack := ""
		if floor.Source == "stack" {
			lowerStack = ", or choose a stack with a lower floor"
		}
		return &errs.ScaffoldError{
			Message: "Node " + nodeVersion + " is too old — " + floor.Label + " needs Node >= " + floor.Min + ".",
			Step:    "preflight",
			Hint:    "Upgrade Node (e.g. `nvm install " + strings.Split(floor.Min, ".")[0] + "`)" + lowerStack + ".",
		}
	}

	if cfg.Git {
		task.Update("git")
		if _, err := proc.Run(ctx, "git", []string{"--version"}, proc.Options{}); err != nil {
			return &errs.ScaffoldError{
				Message: "git was not found on PATH.",
				Step:    "preflight",
				Hint:    "Install git, or pass --no-git to skip repository setup.",
			}
		}
	}
	return nil
}

// majorMinor reads "1.3.5" the way `v.split('.').map(Number)` did: a missing segment is
// 0, an unparsable one NaN, which fails every comparison and so never blocks a run.
func majorMinor(version string) (major, minor float64) {
	parts := strings.Split(version, ".")
	num := func(i int) float64 {
		if i >= len(parts) {
			return 0
		}
		s := strings.TrimSpace(parts[i])
		if s == "" {
			return 0
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return math.NaN()
		}
		return f
	}
	return num(0), num(1)
}
