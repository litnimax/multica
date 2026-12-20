//go:build linux || darwin

package daemon

import (
	"os"
	"slices"
	"testing"

	"github.com/multica-ai/multica/server/pkg/protocol"
)

func TestSharedFoldersOptIn(t *testing.T) {
	for _, root := range []string{"", "/", "/shared/other", "/shared"} {
		t.Setenv("MULTICA_SHARED_ROOT", root)
		if slices.Contains(daemonCommonCapabilities(), protocol.DaemonCapabilitySharedFolders) != (root == "/shared") {
			t.Fatalf("wrong capability for root %q", root)
		}
	}
}

func TestSharedFolders(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"repo/.git/objects", "repo/src", "linked", "plain"} {
		if err := os.MkdirAll(root+"/"+dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string]string{"file": "secret", "repo/.git/HEAD": "ref: refs/heads/main", "linked/.git": "gitdir: ../repo/.git/worktrees/linked", "plain/.git": "invalid"} {
		if err := os.WriteFile(root+"/"+name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(t.TempDir(), root+"/escape"); err != nil {
		t.Fatal(err)
	}
	if got := readSharedFolders(root, "/shared"); got == nil || got.Path != "/shared" || !got.Writable || got.IsGitRepo || !slices.Equal(got.Folders, []string{"linked", "plain", "repo"}) {
		t.Fatalf("root: %+v", got)
	}
	for name, repo := range map[string]bool{"repo": true, "linked": true, "plain": false, "repo/src": false} {
		if got := readSharedFolders(root, "/shared/"+name); got == nil || got.IsGitRepo != repo || got.Folders == nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	for _, path := range []string{"", "shared", "/", "/shared2", "/shared/../shared", "/shared//repo", "/shared/file", "/shared/escape", "/shared/escape/child", "/shared/\x00", "/shared/repo/.git/objects"} {
		if got := readSharedFolders(root, path); got != nil {
			t.Errorf("accepted %q", path)
		}
	}
	if readSharedFolders(root+"/escape", "/shared") != nil {
		t.Fatal("accepted symlink root")
	}
}
