package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/branding"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/errs"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
)

// RawFlags are the parsed command-line values; nil means "not passed".
type RawFlags struct {
	Name   *string
	Web    *string
	Mobile *string
	API    *string
	Docker *bool
	CICD   *bool
	// Agents is a comma-separated id list, or "none".
	Agents *string
	// Skills is a comma-separated pack list, or "none".
	Skills      *string
	Git         bool
	Install     bool
	JSON        bool
	Yes         bool
	DryRun      bool
	Force       bool
	KeepOnError bool
	Verbose     bool
}

// Pre is what flags already answered, handed to the interactive prompts so they only ask
// for the rest. Stack slots use "none" where Config uses "".
type Pre struct {
	DirArg *string
	Web    *string
	Mobile *string
	API    *string
	Docker *bool
	CICD   *bool
	Agents *[]AgentID
	Skills *[]SkillPackID
}

// Answers is the outcome of the interactive prompts.
type Answers struct {
	Dir    string
	Web    string
	Mobile string
	API    string
	Docker bool
	CICD   bool
	Agents []AgentID
	Skills []SkillPackID
}

// Collector runs the interactive prompts; injected so config does not depend on a TTY UI.
type Collector func(pre Pre) (Answers, error)

func noneToEmpty(v *string) *StackID {
	if v == nil {
		return nil
	}
	id := StackID(*v)
	if *v == "none" {
		id = ""
	}
	return &id
}

// parseIDList turns "a,b" into ids, "none" (or empty) into an empty list, and nil into nil.
func parseIDList[T ~string](flag, noun string, valid []T, value *string) (*[]T, error) {
	if value == nil {
		return nil, nil
	}
	var ids []string
	for _, s := range strings.Split(*value, ",") {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
			ids = append(ids, s)
		}
	}
	out := []T{}
	if len(ids) == 0 || (len(ids) == 1 && ids[0] == "none") {
		return &out, nil
	}
	known := map[string]bool{}
	names := make([]string, len(valid))
	for i, v := range valid {
		known[string(v)] = true
		names[i] = string(v)
	}
	var unknown []string
	for _, id := range ids {
		if !known[id] {
			unknown = append(unknown, id)
		}
	}
	if len(unknown) > 0 {
		plural := ""
		if len(unknown) > 1 {
			plural = "s"
		}
		return nil, errs.Usage("Unknown %s%s for %s: %s. Choose from %s (or none).",
			noun, plural, flag, strings.Join(unknown, ", "), strings.Join(names, ", "))
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, T(id))
		}
	}
	return &out, nil
}

// Resolve builds the Config. interactive says whether prompts may run (a TTY on both
// ends and neither --json nor --yes); collect is only called when it is true.
func Resolve(dirArg *string, flags RawFlags, interactive bool, collect Collector) (Config, error) {
	output := "pretty"
	if flags.JSON {
		output = "json"
	}
	dir := ""
	if dirArg != nil {
		dir = *dirArg
	}
	web, mobile, api := noneToEmpty(flags.Web), noneToEmpty(flags.Mobile), noneToEmpty(flags.API)
	docker, cicd := flags.Docker, flags.CICD
	agents, err := parseIDList("--agents", "agent", AgentIDs, flags.Agents)
	if err != nil {
		return Config{}, err
	}
	skills, err := parseIDList("--skills", "skill pack", SkillPackIDs, flags.Skills)
	if err != nil {
		return Config{}, err
	}

	switch {
	case interactive:
		a, err := collect(Pre{
			DirArg: dirArg, Web: flags.Web, Mobile: flags.Mobile, API: flags.API,
			Docker: docker, CICD: cicd, Agents: agents, Skills: skills,
		})
		if err != nil {
			return Config{}, err
		}
		dir = a.Dir
		web, mobile, api = noneToEmpty(&a.Web), noneToEmpty(&a.Mobile), noneToEmpty(&a.API)
		docker, cicd = &a.Docker, &a.CICD
		agents, skills = &a.Agents, &a.Skills
	case dirArg == nil || *dirArg == "":
		return Config{}, errs.Usage("Target directory is required in non-interactive mode, e.g. `%s my-app --web next --api nest --json`.", branding.BinName)
	case flags.Yes:
		web = orDefault(web, YesDefaults.Web)
		mobile = orDefault(mobile, YesDefaults.Mobile)
		api = orDefault(api, YesDefaults.API)
		if docker == nil {
			docker = ptr(YesDefaults.Docker)
		}
		if cicd == nil {
			cicd = ptr(YesDefaults.CICD)
		}
		if agents == nil {
			agents = ptr(append([]AgentID(nil), YesDefaults.Agents...))
		}
		// Skills ride on agents: `--yes --agents none` must not turn into a usage error.
		if skills == nil {
			s := []SkillPackID{}
			if len(*agents) > 0 {
				s = append(s, YesDefaults.Skills...)
			}
			skills = &s
		}
	default:
		// Strict agent mode: anything not stated is off (docker resolves below, AFTER the
		// cicd implication — `--cicd` alone must imply docker, not conflict).
		if cicd == nil {
			cicd = ptr(false)
		}
	}

	if cicd != nil && *cicd && docker != nil && !*docker {
		return Config{}, errs.Usage("--cicd requires Docker; drop --no-docker or drop --cicd.")
	}
	if cicd != nil && *cicd {
		docker = ptr(true)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return Config{}, err
	}
	if dir == "" {
		dir = "."
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(cwd, dir)
	}
	targetDir := fsx.CanonicalizePath(filepath.Clean(dir))
	name := filepath.Base(targetDir)
	if flags.Name != nil {
		name = *flags.Name
	}

	cfg := Config{
		ProjectName: strings.ToLower(name),
		TargetDir:   targetDir,
		Stacks:      Stacks{Web: deref(web), Mobile: deref(mobile), API: deref(api)},
		Docker:      docker != nil && *docker,
		CICD:        cicd != nil && *cicd,
		Agents:      derefList(agents),
		Skills:      derefList(skills),
		Git:         flags.Git,
		Install:     flags.Install,
		Output:      output,
		DryRun:      flags.DryRun,
		Force:       flags.Force,
		KeepOnError: flags.KeepOnError,
		Verbose:     flags.Verbose,
	}
	if err := Validate(cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func ptr[T any](v T) *T { return &v }

func orDefault(v *StackID, def StackID) *StackID {
	if v == nil {
		return &def
	}
	return v
}

func deref(v *StackID) StackID {
	if v == nil {
		return ""
	}
	return *v
}

func derefList[T any](v *[]T) []T {
	if v == nil {
		return []T{}
	}
	return *v
}
