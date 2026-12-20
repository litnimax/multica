package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/auth"
	"github.com/multica-ai/multica/server/internal/middleware"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
	"golang.org/x/crypto/bcrypt"
)

// A screen lock is a UI privacy preference, not a workspace access credential.
type WorkspaceLockResponse struct {
	Version            string `json:"version"`
	IdleTimeoutMinutes int32  `json:"idle_timeout_minutes"`
	LockOnSwitch       bool   `json:"lock_on_switch"`
}

func workspaceLockResponse(version pgtype.UUID, idle int32, onSwitch bool) *WorkspaceLockResponse {
	if !version.Valid {
		return nil
	}
	return &WorkspaceLockResponse{Version: uuidToString(version), IdleTimeoutMinutes: idle, LockOnSwitch: onSwitch}
}

func (h *Handler) attachWorkspaceLock(w http.ResponseWriter, r *http.Request, id pgtype.UUID, resp *WorkspaceResponse) bool {
	lock, err := h.Queries.GetWorkspaceScreenLock(r.Context(), id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to load workspace lock")
		return false
	}
	resp.Lock = workspaceLockResponse(lock.Version, lock.IdleTimeoutMinutes, lock.LockOnSwitch)
	return true
}

func (h *Handler) workspaceLockAccess(w http.ResponseWriter, r *http.Request, ownerOnly bool) (db.Member, db.WorkspaceScreenLock, bool) {
	var lock db.WorkspaceScreenLock
	member, ok := h.workspaceMember(w, r, workspaceIDFromURL(r, "id"))
	if !ok {
		return member, lock, false
	}
	if _, pat := middleware.PersonalAccessTokenFromContext(r.Context()); pat || isMachineCredentialActor(r) || (ownerOnly && member.Role != "owner") {
		writeError(w, http.StatusForbidden, "workspace lock access denied")
		return member, lock, false
	}
	if !h.workspaceLockLimiter.Allow(r.Context(), uuidToString(member.WorkspaceID)+":"+uuidToString(member.UserID)) {
		writeError(w, http.StatusTooManyRequests, "too many workspace lock attempts")
		return member, lock, false
	}
	lock, err := h.Queries.GetWorkspaceScreenLock(r.Context(), member.WorkspaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		if r.Method == http.MethodPut {
			return member, lock, true
		}
		writeError(w, http.StatusConflict, "workspace lock is not enabled")
		return member, lock, false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load workspace lock")
		return member, lock, false
	}
	return member, lock, true
}

func checkWorkspacePassword(w http.ResponseWriter, lock db.WorkspaceScreenLock, password string) bool {
	if len(password) > 72 || bcrypt.CompareHashAndPassword([]byte(lock.PasswordHash), []byte(password)) != nil {
		writeError(w, http.StatusForbidden, "incorrect workspace password")
		return false
	}
	return true
}

func (h *Handler) UnlockWorkspace(w http.ResponseWriter, r *http.Request) {
	_, lock, ok := h.workspaceLockAccess(w, r, false)
	if !ok {
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !checkWorkspacePassword(w, lock, req.Password) {
		return
	}
	// Never return a new version for a password checked against an older one.
	writeJSON(w, http.StatusOK, map[string]string{"version": uuidToString(lock.Version)})
}

func (h *Handler) SetWorkspaceLock(w http.ResponseWriter, r *http.Request) {
	member, lock, ok := h.workspaceLockAccess(w, r, true)
	if !ok {
		return
	}
	var req struct {
		CurrentPassword    string `json:"current_password"`
		Password           string `json:"password"`
		IdleTimeoutMinutes int32  `json:"idle_timeout_minutes"`
		LockOnSwitch       bool   `json:"lock_on_switch"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil || req.IdleTimeoutMinutes < 0 || req.IdleTimeoutMinutes > 1440 {
		writeError(w, http.StatusBadRequest, "invalid workspace lock settings")
		return
	}
	if lock.Version.Valid && !checkWorkspacePassword(w, lock, req.CurrentPassword) {
		return
	}
	hash := lock.PasswordHash
	if !lock.Version.Valid || req.Password != "" {
		if len(req.Password) < 4 || len(req.Password) > 72 {
			writeError(w, http.StatusBadRequest, "password must be 4 to 72 UTF-8 bytes")
			return
		}
		digest, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to hash workspace password")
			return
		}
		hash = string(digest)
	}
	// Compare-and-swap after bcrypt, without holding database locks during hashing.
	var err error
	if lock.Version.Valid {
		_, err = h.Queries.RotateWorkspaceScreenLock(r.Context(), db.RotateWorkspaceScreenLockParams{
			WorkspaceID: member.WorkspaceID, Version: lock.Version, PasswordHash: hash,
			IdleTimeoutMinutes: req.IdleTimeoutMinutes, LockOnSwitch: req.LockOnSwitch,
		})
	} else {
		_, err = h.Queries.CreateWorkspaceScreenLock(r.Context(), db.CreateWorkspaceScreenLockParams{
			WorkspaceID: member.WorkspaceID, PasswordHash: hash,
			IdleTimeoutMinutes: req.IdleTimeoutMinutes, LockOnSwitch: req.LockOnSwitch,
		})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusConflict, "workspace lock changed")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to set workspace lock")
		return
	}
	h.workspaceLockChanged(w, r, member)
}

func (h *Handler) workspaceLockChanged(w http.ResponseWriter, r *http.Request, member db.Member) {
	ws, err := h.Queries.GetWorkspace(r.Context(), member.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load workspace")
		return
	}
	resp := h.workspaceToResponse(ws)
	if !h.attachWorkspaceLock(w, r, ws.ID, &resp) {
		return
	}
	h.publish(protocol.EventWorkspaceUpdated, resp.ID, "member", uuidToString(member.UserID), map[string]any{"workspace": resp})
	w.WriteHeader(http.StatusNoContent)
}

// A code is valid only for the requesting owner's membership, email and lock generation.
func workspaceRecoveryScope(member db.Member, lock db.WorkspaceScreenLock, email string) string {
	return uuidToString(member.ID) + ":" + uuidToString(lock.Version) + ":" + email
}

func (h *Handler) RecoverWorkspaceLock(w http.ResponseWriter, r *http.Request) {
	member, lock, ok := h.workspaceLockAccess(w, r, true)
	if !ok {
		return
	}
	user, err := h.Queries.GetUser(r.Context(), member.UserID)
	if err != nil || user.Email == "" {
		writeError(w, http.StatusInternalServerError, "failed to load owner email")
		return
	}
	code, err := generateCode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate recovery code")
		return
	}
	n, err := h.Queries.SendWorkspaceScreenLockRecovery(r.Context(), db.SendWorkspaceScreenLockRecoveryParams{
		WorkspaceID: member.WorkspaceID, Version: lock.Version,
		RecoveryHash: auth.HashVerificationCodeFor(auth.VerificationPurposeWorkspaceLock, workspaceRecoveryScope(member, lock, user.Email), code),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save recovery code")
		return
	}
	if n == 0 {
		writeError(w, http.StatusTooManyRequests, "try again in a minute")
		return
	}
	if err := h.EmailService.SendVerificationCode(user.Email, code); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to send recovery code")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteWorkspaceLock(w http.ResponseWriter, r *http.Request) {
	member, lock, ok := h.workspaceLockAccess(w, r, true)
	if !ok {
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		Code            string `json:"code"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	params := db.DeleteWorkspaceScreenLockParams{WorkspaceID: member.WorkspaceID, Version: lock.Version, ByPassword: req.Code == ""}
	if params.ByPassword {
		if !checkWorkspacePassword(w, lock, req.CurrentPassword) {
			return
		}
	} else {
		user, err := h.Queries.GetUser(r.Context(), member.UserID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load owner email")
			return
		}
		scope := workspaceRecoveryScope(member, lock, user.Email)
		if !auth.VerifyVerificationCodeHashFor(auth.VerificationPurposeWorkspaceLock, scope, req.Code, lock.RecoveryHash) {
			writeError(w, http.StatusForbidden, "invalid recovery code")
			return
		}
		params.ExpectedHash = lock.RecoveryHash
	}
	n, err := h.Queries.DeleteWorkspaceScreenLock(r.Context(), params)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to disable workspace lock")
		return
	}
	if n == 0 {
		writeError(w, http.StatusForbidden, "workspace lock changed or recovery code expired")
		return
	}
	h.workspaceLockChanged(w, r, member)
}
