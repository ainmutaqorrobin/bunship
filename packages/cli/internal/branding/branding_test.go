package branding_test

import (
	"regexp"
	"testing"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/branding"
)

func TestBinNameFollowsNpmCreateConvention(t *testing.T) {
	t.Parallel()
	// `bun create bunship` / `npm create bunship` resolve to the create-<name> package.
	if want := "create-" + branding.Product; branding.BinName != want {
		t.Errorf("BinName = %q, want %q", branding.BinName, want)
	}
}

func TestProductNameIsNpmSafe(t *testing.T) {
	t.Parallel()
	if !regexp.MustCompile(`^[a-z][a-z0-9-]*$`).MatchString(branding.Product) {
		t.Errorf("Product = %q, want lowercase letters, digits and dashes", branding.Product)
	}
}
