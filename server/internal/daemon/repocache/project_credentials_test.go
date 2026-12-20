package repocache

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProjectCredentials(t *testing.T) {
	identityTestEnvironment(t)
	gitIdentityCommand(t, "config", "--global", "credential.helper", `!f() { echo username=host; echo password=host; }; f`)
	var calls atomic.Int32
	helper := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer fake-task" || !strings.Contains(string(body), "\npath=team/project.git\n") {
			t.Errorf("unexpected credential request: %q", body)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, "username=project\npassword=fake-password\n\n")
	}))
	defer helper.Close()

	t.Run("bare clone and fetch", func(t *testing.T) {
		var redirect atomic.Bool
		remote := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/unexpected" {
				t.Error("Git followed a redirect")
				return
			}
			if redirect.Load() {
				http.Redirect(w, r, "/unexpected", http.StatusFound)
				return
			}
			if user, password, ok := r.BasicAuth(); !ok || user != "project" || password != "fake-password" {
				w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/HEAD") {
				fmt.Fprint(w, "ref: refs/heads/main\n")
			}
		}))
		defer remote.Close()
		t.Setenv("GIT_SSL_NO_VERIFY", "true")
		repoURL := remote.URL + "/team/project.git"
		ctx := WithProjectCredentials(context.Background(), repoURL, helper.URL, "fake-task")
		dest := filepath.Join(t.TempDir(), "bare")
		if err := gitCloneBareContext(ctx, repoURL, dest); err != nil {
			t.Fatal(err)
		}
		before := calls.Load()
		if err := gitFetchContext(ctx, dest); err != nil || calls.Load() == before {
			t.Fatalf("fetch did not obtain fresh credentials: %v", err)
		}
		config, err := os.ReadFile(filepath.Join(dest, "config"))
		if err != nil || strings.Contains(string(config), "fake-") || strings.Contains(string(config), helper.URL) {
			t.Fatalf("unexpected bare config: %s (%v)", config, err)
		}
		redirect.Store(true)
		if err := runGitFetchContext(ctx, dest); err == nil {
			t.Fatal("expected redirect rejection")
		}
	})

	const repo = "https://git.example.org/team/project.git"
	t.Setenv("MULTICA_TOKEN", "fake-task")
	fill := func(t *testing.T, dir, target, password string) {
		t.Helper()
		cmd := newGitCommand("-C", dir, "credential", "fill")
		cmd.Stdin = strings.NewReader("url=" + target + "\n\n")
		out, err := cmd.CombinedOutput()
		if password == "" && err != nil {
			return
		}
		if err != nil || password == "" || !strings.Contains(string(out), "password="+password+"\n") {
			t.Fatalf("credential fill %s: %s (%v)", target, out, err)
		}
	}
	t.Run("agent environment", func(t *testing.T) {
		const other = "https://other.example.org/team/project.git"
		t.Setenv("GIT_CONFIG_KEY_0", "user.name")
		t.Setenv("GIT_CONFIG_VALUE_0", "Test")
		for k, v := range ProjectCredentialEnv([]string{repo, other}, helper.URL, 1) {
			if k == "GIT_CONFIG_KEY_0" || k == "GIT_CONFIG_VALUE_0" {
				t.Fatal("overwrote existing Git config")
			}
			if !strings.HasPrefix(k, "GIT_CONFIG_") {
				t.Fatalf("non-config variable %s", k)
			}
			t.Setenv(k, v)
		}
		dir := t.TempDir()
		fill(t, dir, repo, "fake-password")
		fill(t, dir, other, "fake-password")
		file := filepath.Join(dir, "task.json")
		t.Setenv("MULTICA_TASK_ENV_FILE", file)
		t.Setenv("MULTICA_TOKEN", "stale")
		if err := os.WriteFile(file, []byte(`{"active":true,"env":{"MULTICA_TOKEN":"fake-task"}}`), 0600); err != nil {
			t.Fatal(err)
		}
		fill(t, dir, repo, "fake-password")
		before := calls.Load()
		fill(t, dir, repo+"/nested", "")
		fill(t, dir, repo+"2", "host")
		fill(t, dir, "http://git.example.org/team/project.git", "host")
		fill(t, dir, "https://wrong.example.org/team/project.git", "host")
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		fill(t, dir, repo, "")
		if calls.Load() != before {
			t.Error("helper called for unrelated URL")
		}
	})
	for _, mode := range checkoutModes {
		t.Run(mode.name, func(t *testing.T) {
			f := newExistingCheckoutFixture(t, mode.isolated)
			wt := f.checkout(t, firstTaskID, false)
			bare := f.cache.Lookup("ws-1", f.source)
			cfg := &GitIdentityConfig{SourceRepoURL: repo, CredentialHelperURL: helper.URL, ProjectCredentials: true}
			if err := isolateWorktreeIdentityContext(context.Background(), bare, wt.Path, cfg); err != nil {
				t.Fatal(err)
			}
			assertCommitIdentity(t, wt.Path, "User", "user@example.com")
			fill(t, wt.Path, repo, "fake-password")
			fill(t, bare, repo, "host")
			again := f.checkout(t, secondTaskID, false)
			fill(t, again.Path, repo, "host")
		})
	}
}
