package localmodels

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestToolCommandAlignsPiCodingAgentDir(t *testing.T) {
	fake := newFakeTool(t)
	home := filepath.Join(filepath.Dir(fake.state), "home")
	explicit := filepath.Join(filepath.Dir(fake.state), "custom-pi")
	byokPi := filepath.Join(fake.tool.StateDirectory, "byok-home", ".pi", "agent")
	for _, dir := range []string{filepath.Join(home, ".pi", "agent"), byokPi} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	piDirIn := func(env []string) (string, bool) {
		for _, entry := range env {
			if strings.HasPrefix(entry, "PI_CODING_AGENT_DIR=") {
				return strings.TrimPrefix(entry, "PI_CODING_AGENT_DIR="), true
			}
		}
		return "", false
	}

	// Without model-source.json, tool invocations match the base Pi profile
	// that Runtime discovery probes (still stripping any stale byok-home).
	defaultPi := filepath.Join(home, ".pi", "agent")
	for _, tc := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{name: "blank default", env: map[string]string{"HOME": home, "PI_CODING_AGENT_DIR": ""}, want: defaultPi},
		{name: "custom dir", env: map[string]string{"HOME": home, "pi_coding_agent_dir": explicit}, want: explicit},
		{name: "stale byok dir", env: map[string]string{"HOME": home, "PI_CODING_AGENT_DIR": byokPi}, want: defaultPi},
	} {
		cmd := fake.tool.commandArgs(tc.env, sourceStatusArgs)
		if val, ok := piDirIn(cmd.Env); !ok || val != tc.want {
			t.Fatalf("%s: expected PI_CODING_AGENT_DIR=%q without model-source.json, got %q (ok=%v)", tc.name, tc.want, val, ok)
		}
	}

	// Once model-source.json exists (BYOK, subscription, or local), tool calls
	// isolate PI_CODING_AGENT_DIR to this home's managed gateway-home, omitting
	// it before gateway-home exists instead of passing byok-home or ~/.pi/agent.
	for _, source := range []map[string]any{
		{
			"schema":      modelSourceSchema,
			"mode":        "byok",
			"runtime":     "pi",
			"environment": map[string]string{"PI_CODING_AGENT_DIR": byokPi},
		},
		{
			"schema":      modelSourceSchema,
			"mode":        "subscription",
			"runtime":     "claude",
			"environment": map[string]string{},
		},
		{
			"schema":      modelSourceSchema,
			"mode":        "local",
			"runtime":     "pi",
			"environment": map[string]string{"PI_CODING_AGENT_DIR": byokPi},
		},
	} {
		writeModelSourceJSON(t, fake.tool.StateDirectory, source)
		for _, env := range []map[string]string{
			{"HOME": home},
			{"HOME": home, "pi_coding_agent_dir": explicit},
			{"HOME": home, "PI_CODING_AGENT_DIR": byokPi},
		} {
			if val, ok := piDirIn(fake.tool.commandArgs(env, sourceApplyArgs).Env); ok {
				t.Fatalf("mode=%s env=%v: expected PI_CODING_AGENT_DIR omitted before gateway-home exists, got %q", source["mode"], env, val)
			}
		}
	}

	// A foreign home's legacy ~/.local/share/localmodels/tools/gateway-home is
	// not adopted unless explicitly named in the base environment or local overlay.
	legacyHomeGatewayPi := filepath.Join(home, ".local", "share", "localmodels", "tools", "gateway-home", ".pi", "agent")
	if err := os.MkdirAll(legacyHomeGatewayPi, 0o700); err != nil {
		t.Fatal(err)
	}
	if val, ok := piDirIn(fake.tool.commandArgs(map[string]string{"HOME": home}, sourceStatusArgs).Env); ok {
		t.Fatalf("expected unconfigured foreign legacy gateway-home omitted, got %q", val)
	}

	// When the base environment explicitly points at an existing legacy
	// gateway-home (as install.sh / install.ps1 do), tool invocations keep that
	// legacy profile, while Runtimes no longer follow it in the retired local
	// mode.
	cmdLegacyBase := fake.tool.commandArgs(map[string]string{
		"HOME":                home,
		"PI_CODING_AGENT_DIR": legacyHomeGatewayPi,
	}, sourceApplyArgs)
	if val, ok := piDirIn(cmdLegacyBase.Env); !ok || val != legacyHomeGatewayPi {
		t.Fatalf("expected explicit legacy gateway-home %q, got %q (ok=%v)", legacyHomeGatewayPi, val, ok)
	}
	writeModelSourceJSON(t, fake.tool.StateDirectory, map[string]any{
		"schema":  modelSourceSchema,
		"mode":    "local",
		"runtime": "pi",
	})
	if got := OverlayEnvironment(map[string]string{
		"HOME":                home,
		"PI_CODING_AGENT_DIR": legacyHomeGatewayPi,
	}, fake.tool.StateDirectory)["PI_CODING_AGENT_DIR"]; got != "" {
		t.Fatalf("expected the retired local mode to drop the legacy gateway-home, got %q", got)
	}

	// Once a managed gateway-home Pi profile exists in this home, tool commands
	// and OverlayEnvironment prefer per-home ToolsDirectory(stateDir) over
	// legacy stateDir/gateway-home regardless of base overrides or active mode.
	gatewayPi := filepath.Join(fake.tool.StateDirectory, "gateway-home", ".pi", "agent")
	if err := os.MkdirAll(gatewayPi, 0o700); err != nil {
		t.Fatal(err)
	}
	writeModelSourceJSON(t, fake.tool.StateDirectory, map[string]any{
		"schema":      modelSourceSchema,
		"mode":        "byok",
		"runtime":     "pi",
		"environment": map[string]string{"PI_CODING_AGENT_DIR": byokPi},
	})
	wantStateGateway := "PI_CODING_AGENT_DIR=" + gatewayPi
	for _, env := range []map[string]string{
		{"HOME": home},
		{"HOME": home, "PI_CODING_AGENT_DIR": explicit},
		{"HOME": home, "PI_CODING_AGENT_DIR": byokPi},
		{"HOME": home, "PI_CODING_AGENT_DIR": legacyHomeGatewayPi},
	} {
		cmd := fake.tool.commandArgs(env, sourceStatusArgs)
		if !slices.Contains(cmd.Env, wantStateGateway) {
			t.Fatalf("expected state gateway-home %q in env %v", wantStateGateway, cmd.Env)
		}
	}

	toolsGatewayPi := filepath.Join(ToolsDirectory(fake.tool.StateDirectory), "gateway-home", ".pi", "agent")
	if err := os.MkdirAll(toolsGatewayPi, 0o700); err != nil {
		t.Fatal(err)
	}
	wantToolsGateway := "PI_CODING_AGENT_DIR=" + toolsGatewayPi
	cmdTools := fake.tool.commandArgs(map[string]string{
		"HOME":                home,
		"PI_CODING_AGENT_DIR": byokPi,
	}, sourceApplyArgs)
	if !slices.Contains(cmdTools.Env, wantToolsGateway) {
		t.Fatalf("expected per-home tools gateway-home %q to win in env %v", wantToolsGateway, cmdTools.Env)
	}
	writeModelSourceJSON(t, fake.tool.StateDirectory, map[string]any{
		"schema":      modelSourceSchema,
		"mode":        "local",
		"runtime":     "pi",
		"environment": map[string]string{"PI_CODING_AGENT_DIR": byokPi},
	})
	// The retired local source leaves Runtimes on their own profiles: no
	// managed gateway-home or byok-home survives into discovery.
	if got, ok := OverlayEnvironment(map[string]string{"HOME": home, "PI_CODING_AGENT_DIR": byokPi}, fake.tool.StateDirectory)["PI_CODING_AGENT_DIR"]; ok {
		t.Fatalf("expected local OverlayEnvironment to drop the managed Pi profile, got %q", got)
	}
}

var (
	sourceStatusArgs = []string{"-P", "-s", "-m", "localmodels", "source", "status", "--json"}
	sourceApplyArgs  = []string{"-P", "-s", "-m", "localmodels", "source", "apply", "--mode", "byok", "--json"}
)
