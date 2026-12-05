// Package manifest is the machine-readable summary of a run: the --json contract agents
// parse. Field order and names are part of the API; additions go at the end.
package manifest

import "github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"

// App is one scaffolded workspace app.
type App struct {
	Stack   config.StackID `json:"stack"`
	Kind    string         `json:"kind"`
	Dir     string         `json:"dir"`
	PkgName string         `json:"pkgName"`
	// DevPort is null for apps without a dev server port.
	DevPort    *int    `json:"devPort"`
	Dockerfile *string `json:"dockerfile"`
}

// Tooling describes the root toolchain.
type Tooling struct {
	Linter    string `json:"linter"`
	Formatter string `json:"formatter"`
	Knip      bool   `json:"knip"`
	Husky     bool   `json:"husky"`
	BunLinker string `json:"bunLinker"`
}

// Docker lists the compose files and services written by --docker.
type Docker struct {
	Compose    string   `json:"compose"`
	ComposeDev string   `json:"composeDev"`
	Services   []string `json:"services"`
}

// CICD lists the workflows and the secrets/environments they need.
type CICD struct {
	Workflows       []string `json:"workflows"`
	RequiredSecrets []string `json:"requiredSecrets"`
	Environments    []string `json:"environments"`
}

// AgentHooks lists the after-edit hook configs written for coding agents.
type AgentHooks struct {
	Agents []config.AgentID `json:"agents"`
	Script string           `json:"script"`
	Files  []string         `json:"files"`
}

// Skill is one installed skill.
type Skill struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

// FailedSkill is a skill that could not be fetched; it does not fail the run.
type FailedSkill struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Reason string `json:"reason"`
}

// AgentSkills reports the SKILL.md packs: what landed and what did not.
type AgentSkills struct {
	Packs     []config.SkillPackID `json:"packs"`
	Installed []Skill              `json:"installed"`
	Failed    []FailedSkill        `json:"failed"`
	// Dirs are the root-relative directories the copies were written to.
	Dirs []string `json:"dirs"`
	Lock string   `json:"lock"`
}

// Git records what the finalize step did.
type Git struct {
	Initialized bool `json:"initialized"`
	Committed   bool `json:"committed"`
}

// StepTiming is one step's wall-clock.
type StepTiming struct {
	ID string `json:"id"`
	MS int64  `json:"ms"`
}

// AppTiming is one scaffolder's wall-clock.
type AppTiming struct {
	Stack config.StackID `json:"stack"`
	MS    int64          `json:"ms"`
}

// Timings attribute a run's wall-clock (upstream scaffolder vs install vs our own work).
// Steps in a concurrent stage overlap, so their sum can exceed TotalMS.
type Timings struct {
	TotalMS int64        `json:"totalMs"`
	Steps   []StepTiming `json:"steps"`
	Apps    []AppTiming  `json:"apps"`
}

// Error is the failure block of a failed run.
type Error struct {
	Step    string   `json:"step"`
	Message string   `json:"message"`
	Hint    string   `json:"hint,omitempty"`
	Tail    []string `json:"tail,omitempty"`
}

// Manifest is the run summary.
type Manifest struct {
	OK          bool            `json:"ok"`
	Version     string          `json:"version"`
	DryRun      bool            `json:"dryRun"`
	ProjectName string          `json:"projectName"`
	Root        string          `json:"root"`
	Apps        []App           `json:"apps"`
	Tooling     Tooling         `json:"tooling"`
	Scripts     *OrderedStrings `json:"scripts"`
	Docker      *Docker         `json:"docker"`
	CICD        *CICD           `json:"cicd"`
	AgentHooks  *AgentHooks     `json:"agentHooks"`
	AgentSkills *AgentSkills    `json:"agentSkills"`
	Git         Git             `json:"git"`
	NextSteps   []string        `json:"nextSteps"`
	Timings     *Timings        `json:"timings,omitempty"`
	Error       *Error          `json:"error,omitempty"`
}

// Parts are the run-dependent pieces Build assembles.
type Parts struct {
	Apps        []App
	Scripts     *OrderedStrings
	BunLinker   string
	Docker      *Docker
	CICD        *CICD
	AgentHooks  *AgentHooks
	AgentSkills *AgentSkills
	Git         Git
	Timings     *Timings
}

// Build assembles the manifest for cfg.
func Build(cfg config.Config, version string, p Parts, ok bool, failure *Error) *Manifest {
	next := []string{"cd " + cfg.TargetDir}
	if !cfg.Install {
		next = append(next, "bun install")
	}
	next = append(next,
		"bun run dev            # all dev servers (see dev:* for one app)",
		"bun run check          # lint + format + typecheck + knip")
	if cfg.Docker {
		next = append(next,
			"bun run docker:dev     # every app in Docker, hot reload",
			"bun run docker:prod    # local prod-parity run")
	}
	if cfg.CICD {
		next = append(next, "Push to GitHub and set the deploy secrets listed under `cicd.requiredSecrets` (see deploy/README.md)")
	}
	apps := p.Apps
	if apps == nil {
		apps = []App{}
	}
	scripts := p.Scripts
	if scripts == nil {
		scripts = &OrderedStrings{}
	}
	return &Manifest{
		OK:          ok,
		Version:     version,
		DryRun:      cfg.DryRun,
		ProjectName: cfg.ProjectName,
		Root:        cfg.TargetDir,
		Apps:        apps,
		Tooling: Tooling{
			Linter: "oxlint", Formatter: "oxfmt", Knip: true,
			Husky: cfg.Git, BunLinker: p.BunLinker,
		},
		Scripts:     scripts,
		Docker:      p.Docker,
		CICD:        p.CICD,
		AgentHooks:  p.AgentHooks,
		AgentSkills: p.AgentSkills,
		Git:         p.Git,
		NextSteps:   next,
		Timings:     p.Timings,
		Error:       failure,
	}
}
