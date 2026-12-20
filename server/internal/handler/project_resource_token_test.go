package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestProjectResourceTokenLifecycle(t *testing.T) {
	project := createTestProjectForResources(t, "Repository credentials")
	path := "/api/projects/" + project.ID + "/resources"
	const repo = "https://git.example.org/team/repo"
	const token = "fixture-secret"
	h := *testHandler
	h.VCSSecretBox = nil
	var id string
	request := func(method string, body map[string]any, status int, wantToken string) {
		t.Helper()
		w := httptest.NewRecorder()
		if method == http.MethodPut {
			h.UpdateProjectResource(w, withURLParams(newRequest(method, path+"/"+id, body), "id", project.ID, "resourceId", id))
		} else if method == http.MethodPost {
			h.CreateProjectResource(w, withURLParam(newRequest(method, path, body), "id", project.ID))
		} else {
			h.ListProjectResources(w, withURLParam(newRequest(method, path, nil), "id", project.ID))
		}
		result := w.Body.String()
		if strings.Contains(result, token) || strings.Contains(result, `"access_token"`) || strings.Contains(result, `"access_token_encrypted"`) {
			t.Fatal("response exposed repository credentials")
		}
		if w.Code != status {
			t.Fatalf("%s got %d, want %d: %s", method, w.Code, status, result)
		}
		if status >= 400 {
			return
		}
		if status == http.StatusCreated {
			var created ProjectResourceResponse
			if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
				t.Fatal(err)
			}
			id = created.ID
		}
		flag := `"has_access_token":false`
		if wantToken != "" {
			flag = `"has_access_token":true`
		}
		if !strings.Contains(result, flag) {
			t.Fatalf("missing %s: %s", flag, result)
		}
		row, err := h.Queries.GetProjectResourceInWorkspace(t.Context(), db.GetProjectResourceInWorkspaceParams{
			ID: parseUUID(id), WorkspaceID: parseUUID(testWorkspaceID),
		})
		if err != nil {
			t.Fatal(err)
		}
		if wantToken == "" {
			if row.AccessTokenEncrypted != nil {
				t.Fatal("expected NULL token")
			}
			return
		}
		plain, err := h.VCSSecretBox.Open(row.AccessTokenEncrypted)
		if err != nil || string(plain) != wantToken {
			t.Fatal("stored token did not decrypt to the expected value")
		}
	}
	create := map[string]any{"resource_type": "github_repo", "resource_ref": map[string]string{"url": repo}, "access_token": token}
	request("POST", create, 503, "")
	h.VCSSecretBox = withVCSBox(t)
	request("POST", create, 201, token)
	request("GET", nil, 200, token)
	request("PUT", map[string]any{"label": "renamed"}, 200, token)
	request("PUT", map[string]any{"resource_ref": map[string]string{"url": repo, "ref": "main"}}, 200, token)
	request("PUT", map[string]any{"access_token": token + "2"}, 200, token+"2")
	request("PUT", map[string]any{"access_token": ""}, 200, "")
	request("PUT", map[string]any{"access_token": token}, 200, token)
	request("PUT", map[string]any{"resource_ref": map[string]string{"url": repo + "2"}}, 200, "")
	request("PUT", map[string]any{"access_token": token, "expected_url": repo}, 409, "")
	request("GET", nil, 200, "")
}

func TestProjectResourceTokenValidation(t *testing.T) {
	h := *testHandler
	h.VCSSecretBox = withVCSBox(t)
	const repo = "https://git.example.org/team/repo"
	reject := func(kind, url string, token any) {
		t.Helper()
		w := httptest.NewRecorder()
		ref, _ := json.Marshal(githubRepoRef{URL: url})
		raw, _ := json.Marshal(token)
		if _, ok := h.projectResourceToken(w, raw, kind, ref, db.ProjectResource{}); ok || w.Code != http.StatusBadRequest {
			t.Errorf("expected validation error, got %d", w.Code)
		}
	}
	for _, url := range []string{
		"http://git.example.org/repo", "git@host:repo", "https://user@host/repo", "https://*.example.org/repo",
		"https://host", "https://host/", "https://host//", repo + "/%2e%2e/other", repo + "//sub",
		repo + "?q", repo + "#ref", repo + "?", repo + "#", repo + "%0a", repo + "*", repo + "%2a",
	} {
		reject("github_repo", url, "fixture")
	}
	for _, token := range []any{nil, 1, " x", "x\n", "a\x00b", "a\u00a0b", "a\x7fb"} {
		reject("github_repo", repo, token)
	}
	reject("local_directory", repo, "fixture")
}
