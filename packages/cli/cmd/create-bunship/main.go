// Command create-bunship scaffolds a production-ready Bun monorepo by driving each
// framework's official scaffolder non-interactively, then layering a shared root toolchain.
package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/app"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/branding"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/errs"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/prompts"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/tmpl"
)

// version is set at build time: -ldflags "-X main.version=<package.json version>".
var version = "0.0.0-dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(execute(ctx, os.Args[1:]))
}

func ids[T ~string](v []T) string {
	s := make([]string, len(v))
	for i, x := range v {
		s[i] = string(x)
	}
	return strings.Join(s, ", ")
}

// execute parses args and runs the CLI, returning the exit code: 0 ok, 1 pipeline
// failure, 2 usage error, 130 interrupted.
func execute(ctx context.Context, args []string) int {
	var (
		name, web, mobile, api, agents, skills string
		docker, noDocker, cicd, noCICD         bool
		noGit, noInstall, jsonOut, yes, dryRun bool
		force, keepOnError, verbose            bool
		showVersion, selftest                  bool
	)
	code := app.ExitOK
	cmd := &cobra.Command{
		Use:           branding.BinName + " [dir]",
		Short:         "Scaffold a production-ready Bun monorepo using official framework scaffolders",
		Args:          cobra.MaximumNArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, pos []string) error {
			if showVersion {
				fmt.Fprintln(cmd.OutOrStdout(), version)
				return nil
			}
			if selftest {
				code = runSelftest()
				return nil
			}
			f := cmd.Flags()
			for _, c := range []struct {
				flag  string
				value string
				valid []config.StackID
			}{
				{"web", web, config.WebChoices},
				{"mobile", mobile, config.MobileChoices},
				{"api", api, config.APIChoices},
			} {
				if f.Changed(c.flag) && c.value != "none" && !slices.Contains(c.valid, config.StackID(c.value)) {
					return errs.Usage("option '--%s <stack>' argument '%s' is invalid. Allowed choices are %s, none.",
						c.flag, c.value, ids(c.valid))
				}
			}
			raw := config.RawFlags{
				Git: !noGit, Install: !noInstall, JSON: jsonOut, Yes: yes, DryRun: dryRun,
				Force: force, KeepOnError: keepOnError, Verbose: verbose,
			}
			str := func(flag, v string) *string {
				if f.Changed(flag) {
					return &v
				}
				return nil
			}
			pair := func(on, off string) *bool {
				switch {
				case f.Changed(off):
					return new(false)
				case f.Changed(on):
					return new(true)
				}
				return nil
			}
			raw.Name, raw.Web, raw.Mobile, raw.API = str("name", name), str("web", web), str("mobile", mobile), str("api", api)
			raw.Agents, raw.Skills = str("agents", agents), str("skills", skills)
			raw.Docker, raw.CICD = pair("docker", "no-docker"), pair("cicd", "no-cicd")
			var dir *string
			if len(pos) == 1 {
				dir = &pos[0]
			}
			code = app.Run(ctx, dir, raw, version, app.Env{
				Stderr:      cmd.ErrOrStderr(),
				Interactive: term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())),
				Collect:     prompts.Collect,
				NewReporter: func(output string) report.Reporter {
					if output == "json" {
						return report.NewJSON()
					}
					return report.NewPretty()
				},
			})
			return nil
		},
	}
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return errs.Usage("%s", err) })

	f := cmd.Flags()
	f.SortFlags = false
	f.BoolVarP(&showVersion, "version", "v", false, "output the version number")
	f.StringVar(&name, "name", "", "project name (npm-style)")
	f.StringVar(&web, "web", "", `web frontend (choices: "next", "react-vite", "nuxt", "none")`)
	f.StringVar(&mobile, "mobile", "", `mobile app (choices: "expo", "none")`)
	f.StringVar(&api, "api", "", `API backend (choices: "nest", "express", "hono", "fastify", "none")`)
	f.BoolVar(&docker, "docker", false, "generate Dockerfiles + docker compose")
	f.BoolVar(&noDocker, "no-docker", false, "skip Docker")
	f.BoolVar(&cicd, "cicd", false, "generate GitHub Actions CI + VPS deploy workflows (implies --docker)")
	f.BoolVar(&noCICD, "no-cicd", false, "skip CI/CD workflows")
	f.StringVar(&agents, "agents", "", "format-on-edit hooks for AI coding agents, comma-separated: "+ids(config.AgentIDs)+" or none")
	f.StringVar(&skills, "skills", "", "best-practice skills (SKILL.md) for those agents, comma-separated: "+ids(config.SkillPackIDs)+" or none (stack = one set per selected framework)")
	f.BoolVar(&noGit, "no-git", false, "skip git init/commit (also skips husky hooks)")
	f.BoolVar(&noInstall, "no-install", false, "skip bun install")
	f.BoolVar(&jsonOut, "json", false, "agent mode: non-interactive, prints a machine-readable manifest on stdout")
	f.BoolVarP(&yes, "yes", "y", false, "non-interactive with defaults (next + nest + docker + cicd + claude hooks + stack skills)")
	f.BoolVar(&dryRun, "dry-run", false, "resolve config and print the manifest without writing anything")
	f.BoolVar(&force, "force", false, "allow scaffolding into a non-empty directory")
	f.BoolVar(&keepOnError, "keep-on-error", false, "do not delete the target directory when a step fails")
	f.BoolVar(&verbose, "verbose", false, "stream child process output")
	f.BoolVar(&selftest, "selftest", false, "verify the built binary")
	_ = f.MarkHidden("selftest")

	cmd.SetArgs(args)
	if err := cmd.ExecuteContext(ctx); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "error: %s\n", err)
		return app.ExitUsage // cobra only fails here on argument/flag parsing
	}
	return code
}

// runSelftest checks what a release build must carry, so a packaging regression fails
// the release workflow, not a user.
func runSelftest() int {
	var failures []string
	for _, rel := range []string{"stacks/express/package.json.tpl", "agent-hooks/agent-format.ts.tpl", "docker/next.Dockerfile.tpl"} {
		if _, err := fs.Stat(tmpl.FS, rel); err != nil {
			failures = append(failures, "embedded template missing: "+rel)
		}
	}
	if len(failures) > 0 {
		fmt.Fprintf(os.Stderr, "[selftest] FAIL:\n- %s\n", strings.Join(failures, "\n- "))
		return app.ExitFailure
	}
	fmt.Fprintln(os.Stderr, "[selftest] OK")
	return app.ExitOK
}
