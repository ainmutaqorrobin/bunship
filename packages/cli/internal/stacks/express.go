package stacks

import (
	"context"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/tmpl"
)

// express is the one stack without an official scaffolder — backed by our internal
// template. Resist adding more like it.
var express = &Adapter{
	ID:      "express",
	Kind:    "api",
	Label:   "Express",
	DirName: "api",
	DevPort: 3001,
	Scaffold: func(_ context.Context, a *AppCtx) error {
		return tmpl.CopyDir("stacks/express", a.AppDir, tmpl.Vars{"pkgName": a.PkgName})
	},
	// Nothing credible exists for Express itself (like its scaffolder); the Node.js skill
	// from a Node TSC member covers the layer that matters: async, errors, streams, shutdown.
	Skills: []SkillRef{{
		Source: "mcollina/skills",
		Name:   "node",
		By:     "Matteo Collina (Node.js TSC)",
		About:  "Node.js + TypeScript best practices: async patterns, error handling, streams, graceful shutdown, testing, logging.",
	}},
	Docker: &DockerSpec{
		Template:      "node-api.Dockerfile.tpl",
		ContainerPort: 3001,
		HostPort:      3001,
		HealthPath:    "/health",
		Vars:          map[string]string{"entry": "dist/index.js"},
	},
}
