package computercli

import (
	"context"
	"strings"
	"testing"
)

func TestRuntimeCheckNamesTheNativeSignInStep(t *testing.T) {
	f := newFixture(t)
	f.deps.checkRuntime = func(_ context.Context, runtimeType string, _ runtimeRequest) (runtimeCheck, error) {
		return runtimeCheck{diagnostic: runtimeDiagnostic{
			Type: runtimeType, Status: "authentication_required", Available: true, Version: "1.6.0",
		}}, nil
	}
	f.run("runtime", "check", "pi")
	out := f.stdout.String()
	contains(t, out, "Run pi, then /login")
	if strings.Contains(out, "runtime login") {
		t.Fatalf("native step expected, got %q", out)
	}
}
