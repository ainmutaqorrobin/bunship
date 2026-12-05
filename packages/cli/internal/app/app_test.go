package app_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/app"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/config"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/prompts"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/report"
)

func TestRunExitCodeWhenThePromptsEnd(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		collectErr error
		want       int
		wantStderr bool
	}{
		// Quitting the prompts (Ctrl+C, Esc on the first question, "No" at the summary)
		// is a normal exit: the prompt already printed that nothing was written.
		{"cancelled", prompts.ErrCancelled, app.ExitOK, false},
		{"cancelled, wrapped", errors.Join(errors.New("ctx"), prompts.ErrCancelled), app.ExitOK, false},
		{"prompt failure", errors.New("no tty"), app.ExitFailure, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stderr bytes.Buffer
			env := app.Env{
				Stderr:      &stderr,
				Interactive: true,
				Collect: func(config.Pre) (config.Answers, error) {
					return config.Answers{}, tt.collectErr
				},
				NewReporter: func(string) report.Reporter {
					t.Fatal("a reporter was created although the prompts ended the run")
					return nil
				},
			}
			got := app.Run(context.Background(), nil, config.RawFlags{Git: true, Install: true}, "0.0.0", env)
			if got != tt.want {
				t.Errorf("Run() = %d, want %d", got, tt.want)
			}
			if wrote := stderr.Len() > 0; wrote != tt.wantStderr {
				t.Errorf("Run() stderr = %q, want output: %t", stderr.String(), tt.wantStderr)
			}
		})
	}
}
