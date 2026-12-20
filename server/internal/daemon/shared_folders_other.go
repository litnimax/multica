//go:build !linux && !darwin

package daemon

import "github.com/multica-ai/multica/server/pkg/protocol"

func sharedFoldersEnabled() bool                                  { return false }
func readSharedFolders(root, path string) *protocol.SharedFolders { return nil }
