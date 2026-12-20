package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSharedFoldersOwnerOnly(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	id := createRuntimeLocalSkillTestRuntime(t, testUserID)
	admin := createRuntimeLocalSkillTestMember(t, "admin")
	if _, err := testPool.Exec(t.Context(), `UPDATE agent_runtime SET visibility = 'public' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		user, path string
		status     int
	}{
		{admin, "/shared", http.StatusForbidden},
		{testUserID, "/private", http.StatusBadRequest},
		{testUserID, "/shared", http.StatusServiceUnavailable},
	} {
		r := newRequestAsUser(tc.user, http.MethodGet, "/api/runtimes/"+id+"/shared-folders?path="+tc.path, nil)
		w := httptest.NewRecorder()
		testHandler.ListSharedFolders(w, withURLParams(r, "runtimeId", id))
		if w.Code != tc.status {
			t.Errorf("expected %d got %d: %s", tc.status, w.Code, w.Body.String())
		}
	}
}
