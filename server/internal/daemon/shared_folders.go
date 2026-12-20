//go:build linux || darwin

package daemon

import (
	"io"
	"os"
	"slices"
	"strings"

	"github.com/multica-ai/multica/server/pkg/protocol"
	"golang.org/x/sys/unix"
)

func sharedFoldersEnabled() bool {
	return os.Getenv("MULTICA_SHARED_ROOT") == protocol.SharedRoot
}

// Pin every component before opening the next. No check-then-open by absolute
// path, including for the mount itself or a concurrently replaced child.
func readSharedFolders(root, path string) *protocol.SharedFolders {
	if !protocol.ValidSharedPath(path) {
		return nil
	}
	const flags = unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC | unix.O_RDONLY
	fd, err := unix.Open(root, flags, 0)
	if err != nil {
		return nil
	}
	if rel, ok := strings.CutPrefix(path, protocol.SharedRoot+"/"); ok {
		for part := range strings.SplitSeq(rel, "/") {
			next, err := unix.Openat(fd, part, flags, 0)
			unix.Close(fd)
			if err != nil {
				return nil
			}
			fd = next
		}
	}
	dir := os.NewFile(uintptr(fd), path)
	defer dir.Close()
	listing := &protocol.SharedFolders{Path: path, Folders: []string{},
		Writable: unix.Faccessat(fd, ".", unix.W_OK|unix.X_OK, 0) == nil,
	}
	// Read names only: even on filesystems without d_type, stat relative to
	// the pinned descriptor rather than resolving the display path again.
	for {
		names, err := dir.Readdirnames(256)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil
		}
		for _, name := range names {
			var st unix.Stat_t
			if unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW) != nil {
				continue
			}
			kind := st.Mode & unix.S_IFMT
			if name == ".git" {
				// A linked worktree has a gitfile. Never follow its gitdir
				// pointer or invoke Git on untrusted repository config.
				if kind == unix.S_IFDIR {
					if git, err := unix.Openat(fd, name, flags, 0); err == nil {
						listing.IsGitRepo = unix.Fstatat(git, "HEAD", &st, unix.AT_SYMLINK_NOFOLLOW) == nil && st.Mode&unix.S_IFMT == unix.S_IFREG &&
							unix.Fstatat(git, "objects", &st, unix.AT_SYMLINK_NOFOLLOW) == nil && st.Mode&unix.S_IFMT == unix.S_IFDIR
						unix.Close(git)
					}
				} else if kind == unix.S_IFREG {
					if git, err := unix.Openat(fd, name, unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK|unix.O_RDONLY, 0); err == nil {
						var buf [9]byte
						n, err := unix.Read(git, buf[:])
						listing.IsGitRepo = err == nil && n == len(buf) && string(buf[:8]) == "gitdir: "
						unix.Close(git)
					}
				}
			}
			if kind == unix.S_IFDIR && protocol.ValidSharedPath(path+"/"+name) {
				listing.Folders = append(listing.Folders, name)
				if len(listing.Folders) > 16384 {
					return nil
				}
			}
		}
	}
	slices.Sort(listing.Folders)
	return listing
}
