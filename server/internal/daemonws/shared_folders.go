package daemonws

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

var errFoldersUnavailable = errors.New("shared folders unavailable")

// ListSharedFolders only sends to a locally connected, authorized runtime.
// Never broadcast directory names through the wakeup relay.
func (h *Hub) ListSharedFolders(ctx context.Context, runtimeID, machineKey, path string) (*protocol.SharedFolders, error) {
	var target *client
	h.mu.RLock()
	for c := range h.byRuntime[runtimeID] {
		lease := c.identity.RuntimeLeases[runtimeID]
		if lease != nil && lease.MachineKey == machineKey && slices.Contains(strings.Split(c.identity.Capabilities, ","), protocol.DaemonCapabilitySharedFolders) {
			target = c
			break
		}
	}
	h.mu.RUnlock()
	if target == nil {
		return nil, errFoldersUnavailable
	}
	req := protocol.SharedFoldersRequest{ID: uuid.NewString(), Path: path}
	ch := make(chan *protocol.SharedFolders, 1)
	target.folderRequests.Store(req.ID, ch)
	defer target.folderRequests.Delete(req.ID)
	if !target.trySend(mustMarshalRaw(protocol.Message{Type: protocol.EventDaemonSharedFolders, Payload: mustMarshalRaw(req)})) {
		return nil, errFoldersUnavailable
	}
	select {
	case listing := <-ch:
		return listing, nil
	case <-target.ctx.Done():
		return nil, errFoldersUnavailable
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
