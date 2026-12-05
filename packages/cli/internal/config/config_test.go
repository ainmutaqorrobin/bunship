package config_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/errs"
)

func ptr[T any](v T) *T { return &v }

// flags returns RawFlags with the defaults the CLI parser produces (git and install on).
func flags(f func(*config.RawFlags)) config.RawFlags {
	r := config.RawFlags{Git: true, Install: true}
	if f != nil {
		f(&r)
	}
	return r
}

func noCollector(config.Pre) (config.Answers, error) {
	panic("collector called in non-interactive mode")
}

func TestResolve(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		dir   *string
		flags config.RawFlags
		// Exactly one of check and wantErr is set.
		check   func(t *testing.T, cfg config.Config)
		wantErr *regexp.Regexp
	}{
		{
			name:    "json mode is strict: unspecified stacks stay off",
			dir:     ptr("demo-app"),
			flags:   flags(func(f *config.RawFlags) { f.JSON = true }),
			wantErr: regexp.MustCompile(`Nothing to scaffold`),
		},
		{
			name: "json mode with explicit stacks",
			dir:  ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) {
				f.JSON, f.Web, f.API = true, ptr("next"), ptr("hono")
			}),
			check: func(t *testing.T, cfg config.Config) {
				want := config.Stacks{Web: config.Next, API: config.Hono}
				if cfg.Stacks != want || cfg.Docker || cfg.CICD || cfg.Output != "json" {
					t.Errorf("Resolve() stacks=%+v docker=%t cicd=%t output=%q, want %+v false false \"json\"",
						cfg.Stacks, cfg.Docker, cfg.CICD, cfg.Output, want)
				}
			},
		},
		{
			name:  "--yes applies defaults (next + nest + docker + cicd)",
			dir:   ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) { f.Yes = true }),
			check: func(t *testing.T, cfg config.Config) {
				want := config.Stacks{Web: config.Next, API: config.Nest}
				if cfg.Stacks != want || !cfg.Docker || !cfg.CICD {
					t.Errorf("Resolve() stacks=%+v docker=%t cicd=%t, want %+v true true",
						cfg.Stacks, cfg.Docker, cfg.CICD, want)
				}
			},
		},
		{
			name: "cicd implies docker",
			dir:  ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) {
				f.JSON, f.API, f.CICD = true, ptr("nest"), ptr(true)
			}),
			check: func(t *testing.T, cfg config.Config) {
				if !cfg.Docker {
					t.Errorf("Resolve(--cicd).Docker = false, want true")
				}
			},
		},
		{
			name: "explicit --no-docker with --cicd is a usage error",
			dir:  ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) {
				f.JSON, f.API, f.CICD, f.Docker = true, ptr("nest"), ptr(true), ptr(false)
			}),
			wantErr: regexp.MustCompile(`--cicd requires Docker`),
		},
		{
			name:  "project name derives from the dir basename, lowercased",
			dir:   ptr("Demo-App"),
			flags: flags(func(f *config.RawFlags) { f.JSON, f.API = true, ptr("express") }),
			check: func(t *testing.T, cfg config.Config) {
				if cfg.ProjectName != "demo-app" {
					t.Errorf("Resolve(Demo-App).ProjectName = %q, want %q", cfg.ProjectName, "demo-app")
				}
				if filepath.Base(cfg.TargetDir) != "Demo-App" || !filepath.IsAbs(cfg.TargetDir) {
					t.Errorf("Resolve(Demo-App).TargetDir = %q, want an absolute path ending in Demo-App", cfg.TargetDir)
				}
			},
		},
		{
			name: "invalid explicit --name is a usage error",
			dir:  ptr("demo"),
			flags: flags(func(f *config.RawFlags) {
				f.JSON, f.API, f.Name = true, ptr("express"), ptr("Bad Name")
			}),
			wantErr: regexp.MustCompile(`Invalid project name`),
		},
		{
			name:    "non-interactive without a dir is a usage error",
			flags:   flags(func(f *config.RawFlags) { f.JSON, f.API = true, ptr("express") }),
			wantErr: regexp.MustCompile(`Target directory is required`),
		},
		{
			name:  "json mode without --agents writes no hooks (strict: unstated is off)",
			dir:   ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) { f.JSON, f.API = true, ptr("hono") }),
			check: wantAgents(),
		},
		{
			name:  "--yes defaults to a Claude Code hook",
			dir:   ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) { f.Yes = true }),
			check: wantAgents("claude"),
		},
		{
			name: "comma list is trimmed, lower-cased and de-duplicated",
			dir:  ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) {
				f.JSON, f.API, f.Agents = true, ptr("hono"), ptr(" Cursor, claude ,cursor")
			}),
			check: wantAgents("cursor", "claude"),
		},
		{
			name:  `"none" clears the --yes default`,
			dir:   ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) { f.Yes, f.Agents = true, ptr("none") }),
			check: wantAgents(),
		},
		{
			name: "unknown agent is a usage error naming the valid ids",
			dir:  ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) {
				f.JSON, f.API, f.Agents = true, ptr("hono"), ptr("claude,kiro")
			}),
			wantErr: regexp.MustCompile(`Unknown agent for --agents: kiro.*claude`),
		},
		{
			name: "json mode without --skills installs none",
			dir:  ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) {
				f.JSON, f.API, f.Agents = true, ptr("hono"), ptr("claude")
			}),
			check: wantSkills(),
		},
		{
			name:  "--yes defaults to the stack pack",
			dir:   ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) { f.Yes = true }),
			check: wantSkills("stack"),
		},
		{
			name:  "--yes --agents none drops the skills default instead of erroring",
			dir:   ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) { f.Yes, f.Agents = true, ptr("none") }),
			check: func(t *testing.T, cfg config.Config) {
				wantAgents()(t, cfg)
				wantSkills()(t, cfg)
			},
		},
		{
			name: "extra packs combine with stack and de-duplicate",
			dir:  ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) {
				f.JSON, f.Web, f.Agents, f.Skills = true, ptr("next"), ptr("claude"), ptr("stack, Web-Design,stack")
			}),
			check: wantSkills("stack", "web-design"),
		},
		{
			name: "--skills without an agent is a usage error",
			dir:  ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) {
				f.JSON, f.API, f.Skills = true, ptr("hono"), ptr("stack")
			}),
			wantErr: regexp.MustCompile(`--skills needs at least one agent`),
		},
		{
			name: "unknown pack is a usage error naming the valid ids",
			dir:  ptr("demo-app"),
			flags: flags(func(f *config.RawFlags) {
				f.JSON, f.API, f.Agents, f.Skills = true, ptr("hono"), ptr("claude"), ptr("bun")
			}),
			wantErr: regexp.MustCompile(`Unknown skill pack for --skills: bun.*stack`),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := config.Resolve(tt.dir, tt.flags, false, noCollector)
			if tt.wantErr != nil {
				var usage *errs.UsageError
				if !errors.As(err, &usage) {
					t.Fatalf("Resolve() error = %v, want a *errs.UsageError", err)
				}
				if !tt.wantErr.MatchString(usage.Message) {
					t.Errorf("Resolve() error = %q, want it to match %q", usage.Message, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Resolve() error = %v", err)
			}
			tt.check(t, cfg)
		})
	}
}

func wantAgents(ids ...config.AgentID) func(*testing.T, config.Config) {
	return func(t *testing.T, cfg config.Config) {
		t.Helper()
		if ids == nil {
			ids = []config.AgentID{}
		}
		if !reflect.DeepEqual(cfg.Agents, ids) {
			t.Errorf("Resolve().Agents = %#v, want %#v", cfg.Agents, ids)
		}
	}
}

func wantSkills(ids ...config.SkillPackID) func(*testing.T, config.Config) {
	return func(t *testing.T, cfg config.Config) {
		t.Helper()
		if ids == nil {
			ids = []config.SkillPackID{}
		}
		if !reflect.DeepEqual(cfg.Skills, ids) {
			t.Errorf("Resolve().Skills = %#v, want %#v", cfg.Skills, ids)
		}
	}
}

func TestResolveInteractive(t *testing.T) {
	t.Parallel()
	f := flags(func(f *config.RawFlags) { f.Web, f.CICD, f.Agents = ptr("none"), ptr(true), ptr("cursor") })
	var got config.Pre
	collect := func(pre config.Pre) (config.Answers, error) {
		got = pre
		return config.Answers{
			Dir: "picked-app", Web: "none", Mobile: "expo", API: "hono", Docker: true, CICD: true,
			Agents: []config.AgentID{"cursor"}, Skills: []config.SkillPackID{"stack"},
		}, nil
	}
	cfg, err := config.Resolve(nil, f, true, collect)
	if err != nil {
		t.Fatalf("Resolve(interactive) error = %v", err)
	}

	// The prompts see what the flags answered, with "none" kept as the prompt value.
	if got.DirArg != nil || got.Mobile != nil || got.API != nil || got.Docker != nil || got.Skills != nil {
		t.Errorf("Collector got Pre %+v, want only Web, CICD and Agents set", got)
	}
	if got.Web == nil || *got.Web != "none" || got.CICD == nil || !*got.CICD {
		t.Errorf("Collector got Pre.Web=%v Pre.CICD=%v, want \"none\" and true", got.Web, got.CICD)
	}
	if got.Agents == nil || !reflect.DeepEqual(*got.Agents, []config.AgentID{"cursor"}) {
		t.Errorf("Collector got Pre.Agents = %v, want [cursor]", got.Agents)
	}

	// Its answers become the config, "none" mapping to no stack.
	wantStacks := config.Stacks{Mobile: config.Expo, API: config.Hono}
	if cfg.Stacks != wantStacks || filepath.Base(cfg.TargetDir) != "picked-app" || cfg.ProjectName != "picked-app" {
		t.Errorf("Resolve(interactive) stacks=%+v target=%q name=%q, want %+v .../picked-app picked-app",
			cfg.Stacks, cfg.TargetDir, cfg.ProjectName, wantStacks)
	}
	if !cfg.Docker || !cfg.CICD || cfg.Output != "pretty" {
		t.Errorf("Resolve(interactive) docker=%t cicd=%t output=%q, want true true \"pretty\"",
			cfg.Docker, cfg.CICD, cfg.Output)
	}
}

func TestResolveInteractiveCollectorError(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("quit")
	_, err := config.Resolve(nil, flags(nil), true, func(config.Pre) (config.Answers, error) {
		return config.Answers{}, sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Errorf("Resolve() error = %v, want the collector's error", err)
	}
}
