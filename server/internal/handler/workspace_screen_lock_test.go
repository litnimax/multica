package handler

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/multica-ai/multica/server/internal/auth"
	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

func workspaceLockFixture(t *testing.T) (string, func(http.HandlerFunc, string, string, string, any) *testutil.Response) {
	t.Helper()
	ws := dbfx.Workspace(t, "Screen lock", "screen-lock-"+uuid.NewString())
	dbfx.Member(t, ws, testUserID, "owner")
	t.Cleanup(func() { dbfx.Exec(t, `DELETE FROM workspace_screen_lock WHERE workspace_id = $1`, ws) })
	return ws, func(handler http.HandlerFunc, method, path, user string, body any) *testutil.Response {
		t.Helper()
		req := newRequest(method, "/api/workspaces/"+ws+path, body)
		req.Header.Set("X-User-ID", user)
		req.Header.Set("X-Workspace-ID", ws)
		return testutil.Call(t, handler, withURLParam(req, "id", ws))
	}
}

func TestWorkspaceScreenLockLifecycle(t *testing.T) {
	ws, call := workspaceLockFixture(t)
	guest := dbfx.User(t, "Guest", uuid.NewString()+"@example.com")
	dbfx.Member(t, ws, guest, "guest")
	admin := dbfx.User(t, "Admin", uuid.NewString()+"@example.com")
	dbfx.Member(t, ws, admin, "admin")
	h := *testHandler
	h.Bus = events.New()
	var updates []*WorkspaceLockResponse
	h.Bus.Subscribe(protocol.EventWorkspaceUpdated, func(e events.Event) {
		updates = append(updates, e.Payload.(map[string]any)["workspace"].(WorkspaceResponse).Lock)
	})
	password := map[string]any{"password": "🔑", "idle_timeout_minutes": 1440, "lock_on_switch": true}
	call(h.SetWorkspaceLock, "PUT", "/lock", admin, password).Want(403)
	call(h.SetWorkspaceLock, "PUT", "/lock", testUserID, password).Want(204)
	if len(updates) != 1 || updates[0] == nil || updates[0].Version == "" {
		t.Fatal("missing lock update")
	}
	var list []WorkspaceResponse
	req := newRequest("GET", "/api/workspaces", nil)
	req.Header.Set("X-User-ID", guest)
	resp := testutil.Call(t, testHandler.ListWorkspaces, req).Want(200).JSON(&list)
	if len(list) != 1 || list[0].Lock == nil || *list[0].Lock != *updates[0] || list[0].Lock.IdleTimeoutMinutes != 1440 || !list[0].Lock.LockOnSwitch || strings.Contains(resp.Body.String(), "hash") {
		t.Fatalf("unexpected guest response: %s", resp.Body)
	}
	call(testHandler.UnlockWorkspace, "POST", "/unlock", guest, map[string]string{"password": "incorrect"}).Want(403)
	if got := call(testHandler.UnlockWorkspace, "POST", "/unlock", guest, password).Want(200).Map(); len(got) != 1 || got["version"] != updates[0].Version {
		t.Fatalf("unlock = %v", got)
	}
	call(testHandler.SetWorkspaceLock, "PUT", "/lock", testUserID, password).Want(403)
	call(testHandler.DeleteWorkspaceLock, "DELETE", "/lock", testUserID, map[string]string{"current_password": "wrong"}).Want(403)
	current := map[string]string{"current_password": "🔑"}
	call(h.SetWorkspaceLock, "PUT", "/lock", testUserID, current).Want(204)
	if len(updates) != 2 || updates[1].Version == updates[0].Version || updates[1].IdleTimeoutMinutes != 0 {
		t.Fatal("settings change must rotate version")
	}
	call(testHandler.UnlockWorkspace, "POST", "/unlock", guest, password).Want(200)
	call(h.DeleteWorkspaceLock, "DELETE", "/lock", testUserID, current).Want(204)
	if len(updates) != 3 || updates[2] != nil {
		t.Fatal("missing disable event")
	}
	if lock, present := call(testHandler.GetWorkspace, "GET", "", guest, nil).Want(200).Map()["lock"]; !present || lock != nil {
		t.Fatal("disabled lock must be explicit null")
	}
}

func TestWorkspaceScreenLockRecoveryAndRotation(t *testing.T) {
	t.Setenv(auth.VerificationCodeSecretEnv, "screen-lock-test-secret")
	ws, call := workspaceLockFixture(t)
	second := dbfx.User(t, "Other owner", uuid.NewString()+"@example.com")
	dbfx.Member(t, ws, second, "owner")
	call(testHandler.SetWorkspaceLock, "PUT", "/lock", testUserID, map[string]string{"password": "original"}).Want(204)
	call(testHandler.RecoverWorkspaceLock, "POST", "/lock/recovery", testUserID, nil).Want(204)
	call(testHandler.RecoverWorkspaceLock, "POST", "/lock/recovery", testUserID, nil).Want(429)
	redeem := map[string]string{"code": lastSentVerificationCode(t, handlerTestEmail)}
	call(testHandler.DeleteWorkspaceLock, "DELETE", "/lock", second, redeem).Want(403)
	old, err := testHandler.Queries.GetWorkspaceScreenLock(t.Context(), parseUUID(ws))
	if err != nil || old.PasswordHash == "original" || old.RecoveryHash == redeem["code"] {
		t.Fatal("expected stored digests")
	}
	call(testHandler.SetWorkspaceLock, "PUT", "/lock", testUserID, map[string]string{"current_password": "original", "password": "replacement"}).Want(204)
	call(testHandler.DeleteWorkspaceLock, "DELETE", "/lock", testUserID, redeem).Want(403)
	call(testHandler.UnlockWorkspace, "POST", "/unlock", second, map[string]string{"password": "original"}).Want(403)
	// Simulate a writer that finished checking the old password after rotation.
	if _, err := testHandler.Queries.RotateWorkspaceScreenLock(t.Context(), db.RotateWorkspaceScreenLockParams{WorkspaceID: old.WorkspaceID, Version: old.Version, PasswordHash: old.PasswordHash}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("stale update: %v", err)
	}
	if n, err := testHandler.Queries.DeleteWorkspaceScreenLock(t.Context(), db.DeleteWorkspaceScreenLockParams{WorkspaceID: old.WorkspaceID, Version: old.Version, ByPassword: true}); err != nil || n != 0 {
		t.Fatalf("stale delete: %d, %v", n, err)
	}
	call(testHandler.RecoverWorkspaceLock, "POST", "/lock/recovery", testUserID, nil).Want(204)
	redeem["code"] = lastSentVerificationCode(t, handlerTestEmail)
	call(testHandler.DeleteWorkspaceLock, "DELETE", "/lock", testUserID, redeem).Want(204)
	call(testHandler.UnlockWorkspace, "POST", "/unlock", second, map[string]string{"password": "replacement"}).Want(409)
}

func TestWorkspaceScreenLockLimits(t *testing.T) {
	_, call := workspaceLockFixture(t)
	for _, body := range []map[string]any{{"password": "123"}, {"password": strings.Repeat("é", 37)}, {"password": "1234", "idle_timeout_minutes": -1}, {"password": "1234", "idle_timeout_minutes": 1441}} {
		call(testHandler.SetWorkspaceLock, "PUT", "/lock", testUserID, body).Want(400)
	}
	password := strings.Repeat("é", 36)
	call(testHandler.SetWorkspaceLock, "PUT", "/lock", testUserID, map[string]string{"password": password}).Want(204)
	for range 5 {
		call(testHandler.UnlockWorkspace, "POST", "/unlock", testUserID, map[string]string{"password": password + "x"}).Want(403)
	}
	call(testHandler.UnlockWorkspace, "POST", "/unlock", testUserID, map[string]string{"password": password}).Want(429)
}

func TestWorkspaceScreenLockTeardown(t *testing.T) {
	ws, call := workspaceLockFixture(t)
	call(testHandler.SetWorkspaceLock, "PUT", "/lock", testUserID, map[string]string{"password": "original"}).Want(204)
	call(testHandler.DeleteWorkspace, "DELETE", "", testUserID, nil).Want(204)
	if _, err := testHandler.Queries.GetWorkspaceScreenLock(t.Context(), parseUUID(ws)); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("lock after workspace deletion: %v", err)
	}
}
