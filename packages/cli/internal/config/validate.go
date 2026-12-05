package config

import "github.com/ainmutaqorrobin/bunship/packages/cli/internal/errs"

// Validate rejects configurations no step could act on.
func Validate(cfg Config) error {
	if !ProjectNameRe.MatchString(cfg.ProjectName) {
		return errs.Usage(`Invalid project name "%s". Use lowercase kebab-case: letters, digits and dashes, starting with a letter (e.g. "my-startup").`, cfg.ProjectName)
	}
	if len(cfg.ProjectName) > 100 {
		return errs.Usage("Project name is too long (max 100 characters).")
	}
	if cfg.Stacks.Web == "" && cfg.Stacks.Mobile == "" && cfg.Stacks.API == "" {
		return errs.Usage("Nothing to scaffold: select at least one of --web, --mobile or --api.")
	}
	if cfg.CICD && !cfg.Docker {
		return errs.Usage("--cicd requires Docker; drop --no-docker or drop --cicd.")
	}
	if len(cfg.Skills) > 0 && len(cfg.Agents) == 0 {
		return errs.Usage("--skills needs at least one agent to install for; add --agents <ids> or drop --skills.")
	}
	return nil
}
