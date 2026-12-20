package daemonws

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/pkg/protocol"
)

func TestSharedFoldersSocketScope(t *testing.T) {
	h := NewHub()
	c := attachDaemonTestClient(h, "rt")
	c.ctx, c.hub = t.Context(), h
	c.identity.RuntimeLeases = map[string]*RuntimeLease{"rt": {MachineKey: "machine"}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := h.ListSharedFolders(ctx, "rt", "machine", "/shared"); err == nil {
		t.Fatal("accepted unsupported daemon")
	}
	c.identity.Capabilities = protocol.DaemonCapabilitySharedFolders
	if _, err := h.ListSharedFolders(ctx, "rt", "other", "/shared"); err == nil {
		t.Fatal("accepted different machine")
	}
	done := make(chan *protocol.SharedFolders, 1)
	go func() {
		listing, _ := h.ListSharedFolders(ctx, "rt", "machine", "/shared")
		done <- listing
	}()
	select {
	case frame := <-c.send:
		var msg protocol.Message
		var req protocol.SharedFoldersRequest
		if json.Unmarshal(frame, &msg) != nil || msg.Type != protocol.EventDaemonSharedFolders || json.Unmarshal(msg.Payload, &req) != nil || req.Path != "/shared" {
			t.Fatalf("bad frame %s", frame)
		}
		result := protocol.SharedFoldersResult{ID: req.ID}
		other := &client{hub: h}
		other.handleFrame(mustMarshalRaw(protocol.Message{Type: protocol.EventDaemonSharedFoldersResult, Payload: mustMarshalRaw(result)}))
		result.Listing = &protocol.SharedFolders{Path: req.Path, Folders: []string{}}
		c.handleFrame(mustMarshalRaw(protocol.Message{Type: protocol.EventDaemonSharedFoldersResult, Payload: mustMarshalRaw(result)}))
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if listing := <-done; listing == nil || listing.Path != "/shared" {
		t.Fatalf("bad result %+v", listing)
	}
	cancel()
	if _, err := h.ListSharedFolders(ctx, "rt", "machine", "/shared"); err != context.Canceled {
		t.Fatalf("cancel: %v", err)
	}
	c.folderRequests.Range(func(_, _ any) bool { t.Error("pending request leaked"); return false })
}
