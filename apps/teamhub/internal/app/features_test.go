package app

import (
	"reflect"
	"slices"
	"testing"

	"github.com/riverqueue/river"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/config"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/permissionreview"
)

// registeredKinds reads the job kinds registered in workers. River keeps its
// worker map unexported, so the test reads the field directly.
func registeredKinds(workers *river.Workers) []string {
	kinds := reflect.ValueOf(workers).Elem().FieldByName("workersMap").MapKeys()
	names := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		names = append(names, kind.String())
	}
	slices.Sort(names)
	return names
}

// Every deployment registers the connected app jobs, because a Composio key
// can be saved at run time; each job checks for the key when it runs.
var externalAppKinds = []string{
	"external.connection_cleanup", "external.connection_reconcile", "external.connection_reconcile_sweep",
	"external.mail_connection", "external.mail_import", "external.mail_sync", "external.mail_sync_sweep",
	"external.reauthorization",
	"listener.poll", "listener.sweep", "maintenance.proactive_listener_sweep",
	"typedcard.connection_auth_reconcile", "typedcard.connection_auth_settle", "typedcard.profile_setup_reminder",
}

// The optional features a configuration turns on register their River kinds
// and periodic jobs; a feature whose startup configuration is missing
// registers none of them.
func TestOptionalFeaturesRegisterFromConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name     string
		judge    bool
		kinds    []string
		periodic int
	}{
		{
			// .env.example: a judge model, no Composio key.
			name: "default deployment", judge: true,
			kinds: externalAppKinds, periodic: 5,
		},
		{name: "nothing configured", kinds: externalAppKinds, periodic: 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &App{cfg: config.ForTest()}
			features := newFeatureSet()
			var judge permissionreview.Judge
			if tc.judge {
				judge = allowingJudge{}
			}
			a.registerPermissionReview(config.PermissionReviewConfig{}, nil, judge)
			a.addExternalAppJobs(features, true)

			want := slices.Clone(tc.kinds)
			slices.Sort(want)
			if got := registeredKinds(features.workers); !slices.Equal(got, want) {
				t.Fatalf("River kinds:\n got %v\nwant %v", got, want)
			}
			if len(features.periodic) != tc.periodic {
				t.Fatalf("periodic jobs = %d, want %d", len(features.periodic), tc.periodic)
			}
			if a.permissionReviewEnabled() != tc.judge {
				t.Fatalf("judge=%v", a.permissionReviewEnabled())
			}
		})
	}
}

// Without app listeners (Reminder jobs skipped) the listener jobs stay out.
func TestExternalAppJobsWithoutListeners(t *testing.T) {
	features := newFeatureSet()
	(&App{cfg: config.ForTest()}).addExternalAppJobs(features, false)
	got := registeredKinds(features.workers)
	for _, kind := range []string{"listener.poll", "listener.sweep", "maintenance.proactive_listener_sweep"} {
		if slices.Contains(got, kind) {
			t.Fatalf("%s registered without app listeners", kind)
		}
	}
	if len(features.periodic) != 3 {
		t.Fatalf("periodic jobs = %d, want the 3 connected app sweeps", len(features.periodic))
	}
}
