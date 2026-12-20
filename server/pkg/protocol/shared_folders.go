package protocol

import (
	"path"
	"strings"
	"unicode/utf8"
)

const (
	SharedRoot                     = "/shared"
	DaemonCapabilitySharedFolders  = "shared-folders-v1"
	EventDaemonSharedFolders       = "daemon:shared_folders"
	EventDaemonSharedFoldersResult = "daemon:shared_folders_result"
)

func ValidSharedPath(p string) bool {
	return (p == SharedRoot || strings.HasPrefix(p, SharedRoot+"/")) &&
		len(p) <= 4096 && path.Clean(p) == p && strings.TrimSpace(p) == p &&
		utf8.ValidString(p) && !strings.ContainsAny(p, "\\\x00") && !strings.Contains(p+"/", "/.git/")
}

type SharedFoldersRequest struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

type SharedFoldersResult struct {
	ID      string         `json:"id"`
	Listing *SharedFolders `json:"listing"`
}

type SharedFolders struct {
	Path      string   `json:"path"`
	Folders   []string `json:"folders"`
	IsGitRepo bool     `json:"is_git_repo"`
	Writable  bool     `json:"writable"`
}
