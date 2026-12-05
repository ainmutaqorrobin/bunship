// Package config turns flags (and, interactively, prompt answers) into the immutable
// project configuration every step reads.
package config

import "regexp"

// StackID names a framework adapter.
type StackID string

// Stack ids, by slot.
const (
	Next      StackID = "next"
	ReactVite StackID = "react-vite"
	Nuxt      StackID = "nuxt"
	Expo      StackID = "expo"
	Nest      StackID = "nest"
	Express   StackID = "express"
	Hono      StackID = "hono"
	Fastify   StackID = "fastify"
)

// Choices per slot, as the --web / --mobile / --api flags accept them (plus "none").
var (
	WebChoices    = []StackID{Next, ReactVite, Nuxt}
	MobileChoices = []StackID{Expo}
	APIChoices    = []StackID{Nest, Express, Hono, Fastify}
)

// AgentID names a coding agent we can write an after-edit format/lint hook for.
type AgentID string

// AgentIDs in display order (see package agents).
var AgentIDs = []AgentID{"claude", "cursor", "copilot", "codex", "gemini", "windsurf"}

// SkillPackID names an installable skill pack (see package skills). "stack" is the
// per-framework set derived from the chosen adapters; the rest are stack-independent.
type SkillPackID string

// SkillPackIDs in display order.
var SkillPackIDs = []SkillPackID{"stack", "web-design", "frontend-design"}

// Stacks is the selection per slot; "" means none.
type Stacks struct {
	Web    StackID
	Mobile StackID
	API    StackID
}

// Config is the resolved project configuration.
type Config struct {
	// ProjectName is npm-valid kebab case; also the workspace scope (@name/web).
	ProjectName string
	// TargetDir is the absolute path of the repo to create.
	TargetDir string
	Stacks    Stacks
	Docker    bool
	// CICD implies Docker.
	CICD bool
	// Agents to write an after-edit oxlint/oxfmt hook for; empty = none.
	Agents []AgentID
	// Skills packs for those agents; empty = none. Requires Agents.
	Skills []SkillPackID
	// Git false means no git init/commit and no husky wiring at all.
	Git     bool
	Install bool
	// Output is "pretty" or "json".
	Output      string
	DryRun      bool
	Force       bool
	KeepOnError bool
	Verbose     bool
}

// HasSkillPack reports whether id is selected.
func (c Config) HasSkillPack(id SkillPackID) bool {
	for _, s := range c.Skills {
		if s == id {
			return true
		}
	}
	return false
}

// HasAgent reports whether id is selected.
func (c Config) HasAgent(id AgentID) bool {
	for _, a := range c.Agents {
		if a == id {
			return true
		}
	}
	return false
}

// YesDefaults are applied by --yes for anything not given explicitly.
var YesDefaults = struct {
	Web, Mobile, API StackID
	Docker, CICD     bool
	Agents           []AgentID
	Skills           []SkillPackID
}{Next, "", Nest, true, true, []AgentID{"claude"}, []SkillPackID{"stack"}}

// ProjectNameRe is the accepted project name shape.
var ProjectNameRe = regexp.MustCompile(`^[a-z](?:[a-z0-9-]*[a-z0-9])?$`)
