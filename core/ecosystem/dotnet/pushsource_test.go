package dotnet

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/rigsmith/rigsmith/core/plugin"
)

// pushTo publishes a packed Acme.Lib to source and returns the response and
// the `dotnet` arguments the push ran with (nil when nothing ran).
func pushTo(t *testing.T, source string, dryRun bool) (plugin.PublishResponse, []string) {
	t.Helper()
	t.Setenv("NUGET_API_KEY", "")
	wasPush := pushRunner
	t.Cleanup(func() { pushRunner = wasPush })
	var args []string
	pushRunner = func(_ context.Context, _ string, _ string, a ...string) (string, string, error) {
		args = a
		return pushOutputPushed, "", nil
	}
	resp, err := (&Adapter{}).Publish(context.Background(), plugin.PublishRequest{
		RepoRoot:      "/repo",
		Package:       plugin.Package{Name: "Acme.Lib", Version: "1.2.0", ManifestPath: "src/Acme.Lib/Acme.Lib.csproj"},
		ArtifactPath:  "/pack/packages/Acme.Lib.1.2.0.nupkg",
		PackageSource: source,
		DryRun:        dryRun,
	})
	if err != nil {
		t.Fatal(err)
	}
	return resp, args
}

// sourceArg is the value after --source in a push's arguments.
func sourceArg(args []string) string {
	if i := slices.Index(args, "--source"); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

// With no packageSource, the push goes to nuget.org by URL. It used to go to
// the source named "nuget", which a GitHub runner doesn't have (setup-dotnet
// registers "nuget.org"), and the release failed with "source 'nuget' is invalid".
func TestPublishDefaultsToTheNuGetOrgV3URL(t *testing.T) {
	_, args := pushTo(t, "", false)
	if got := sourceArg(args); got != "https://api.nuget.org/v3/index.json" {
		t.Errorf("push --source = %q, want nuget.org's v3 index URL (args %v)", got, args)
	}
}

// A configured packageSource, URL or NuGet.config name, is pushed to as given.
func TestPublishPushesToAnExplicitPackageSource(t *testing.T) {
	for _, source := range []string{"https://feed.example/v3/index.json", "nuget", "github"} {
		_, args := pushTo(t, source, false)
		if got := sourceArg(args); got != source {
			t.Errorf("packageSource %q: push --source = %q (args %v)", source, got, args)
		}
	}
}

// A dry run runs nothing, but names the exact push it would run, source
// included, so a source that won't resolve shows before a real release.
func TestPublishDryRunNamesThePushCommandAndSource(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"", "https://api.nuget.org/v3/index.json"},
		{"github", "github"},
	} {
		resp, args := pushTo(t, tc.source, true)
		if args != nil {
			t.Fatalf("dry run ran dotnet %v", args)
		}
		if resp.Published {
			t.Errorf("dry run reported Published")
		}
		want := "dotnet nuget push /pack/packages/Acme.Lib.1.2.0.nupkg --source " + tc.want + " --skip-duplicate --force-english-output"
		if !strings.Contains(resp.Message, want) {
			t.Errorf("packageSource %q: dry-run message = %q, want it to contain %q", tc.source, resp.Message, want)
		}
	}
}

// A source URL can carry credentials (https://user:token@…). The messages,
// dry run and real push alike, mask the password; the push itself is given
// the source as configured, password included.
func TestPublishMasksSourceCredentialsInMessages(t *testing.T) {
	const source = "https://alice:s3cret-token@feed.example/v3/index.json"
	resp, _ := pushTo(t, source, true)
	if strings.Contains(resp.Message, "s3cret-token") {
		t.Errorf("dry-run message leaks the password: %q", resp.Message)
	}
	if !strings.Contains(resp.Message, "--source https://alice:xxxxx@feed.example/v3/index.json") {
		t.Errorf("dry-run message = %q, want the push command with the source masked", resp.Message)
	}

	resp, args := pushTo(t, source, false)
	if strings.Contains(resp.Message, "s3cret-token") {
		t.Errorf("push message leaks the password: %q", resp.Message)
	}
	if got := sourceArg(args); got != source {
		t.Errorf("push --source = %q, want the configured source unmasked", got)
	}
}

// A failed push's error echoes the command, --source included. The source's
// password is masked there, as the API key already was; the push still got
// the source as configured. The source is masked before the key: a key that
// also occurs in the URL (here the host) must not stop the source matching
// and leave its percent-encoded password behind.
func TestPublishMasksSourceCredentialsInAFailedPush(t *testing.T) {
	for _, tc := range []struct {
		name, source, key, wantShown string
		secrets                      []string
	}{
		{"plain password", "https://alice:s3cret-token@feed.example/v3/index.json", "key-abc123",
			"https://alice:xxxxx@feed.example/v3/index.json", []string{"s3cret-token", "key-abc123"}},
		{"key inside the URL, encoded password", "https://alice:s3cret%40token@feed.example/v3/index.json", "feed",
			"https://alice:xxxxx@***.example/v3/index.json", []string{"s3cret%40token", "s3cret@token"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("NUGET_API_KEY", tc.key)
			wasPush := pushRunner
			t.Cleanup(func() { pushRunner = wasPush })
			var args []string
			// NuGet also names the push endpoint it resolved from the index,
			// credentials and all: a form of the source no whole-source match
			// catches, which only the password masking does.
			endpoint := strings.Replace(tc.source, "/v3/index.json", "/api/v2/package", 1)
			pushRunner = func(_ context.Context, _ string, name string, a ...string) (string, string, error) {
				args = a
				return "", "", errors.New(name + " " + strings.Join(a, " ") + ": exit status 1: Pushing to '" + endpoint + "'... Response status code does not indicate success: 401 (Unauthorized).")
			}
			_, err := (&Adapter{}).Publish(context.Background(), plugin.PublishRequest{
				RepoRoot:      "/repo",
				Package:       plugin.Package{Name: "Acme.Lib", Version: "1.2.0", ManifestPath: "src/Acme.Lib/Acme.Lib.csproj"},
				ArtifactPath:  "/pack/packages/Acme.Lib.1.2.0.nupkg",
				PackageSource: tc.source,
			})
			if err == nil {
				t.Fatal("failed push returned no error")
			}
			for _, secret := range tc.secrets {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("failed-push error leaks %q: %v", secret, err)
				}
			}
			if !strings.Contains(err.Error(), "--source "+tc.wantShown) {
				t.Errorf("failed-push error = %v, want the command with the source masked", err)
			}
			if got := sourceArg(args); got != tc.source {
				t.Errorf("push --source = %q, want the configured source unmasked", got)
			}
		})
	}
}

// Without a packed .nupkg, a dry run names the one Publish would pack.
func TestPublishDryRunWithoutAnArtifactNamesThePackedNupkg(t *testing.T) {
	resp, err := (&Adapter{}).Publish(context.Background(), plugin.PublishRequest{
		RepoRoot: "/repo",
		Package:  plugin.Package{Name: "Acme.Lib", Version: "1.2.0", ManifestPath: "src/Acme.Lib/Acme.Lib.csproj"},
		DryRun:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resp.Message, "would pack+push") || !strings.Contains(resp.Message, "dotnet nuget push Acme.Lib.1.2.0.nupkg --source https://api.nuget.org/v3/index.json") {
		t.Errorf("dry-run message = %q, want pack+push and the push command", resp.Message)
	}
}
