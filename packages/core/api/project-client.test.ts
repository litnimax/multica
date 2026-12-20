// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiClient } from "./client";

const project = {
  id: "project", workspace_id: "workspace", title: "Project", description: null,
  icon: null, status: "planned", priority: "none", lead_type: null, lead_id: null,
  created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z",
};

const endpoints = ["list", "get", "create", "update"] as const;
afterEach(() => vi.unstubAllGlobals());

describe("project API response boundaries", () => {
  it("only exposes repository token presence and tolerates older or malformed responses", async () => {
    const ref = { url: "https://example.org/team/repo" };
    const row = { id: "r", resource_type: "github_repo" as const, resource_ref: ref };
    const bodies = [
      { resources: [row, { ...row, has_access_token: "true" }] },
      { ...row, has_access_token: true, access_token: "never-cache" },
      { id: 42 },
      { resources: "bad" },
    ];
    vi.stubGlobal("fetch", vi.fn(async () => Response.json(bodies.shift())));
    const client = new ApiClient("https://api.example.test");
    expect((await client.listProjectResources("p")).resources.map(r => r.has_access_token)).toEqual([false, false]);
    const created = await client.createProjectResource("p", { ...row, access_token: "never-cache" });
    expect(created.has_access_token).toBe(true);
    expect(created).not.toHaveProperty("access_token");
    expect(await client.updateProjectResource("p", "r", { access_token: "" })).toMatchObject({ id: "" });
    expect(await client.listProjectResources("p")).toEqual({ resources: [], total: 0 });
  });

  it.each(endpoints)("validates %s responses from older backends", async (endpoint) => {
    const body = endpoint === "list" ? { projects: [project], total: 1 } : project;
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async () =>
      new Response(JSON.stringify(body), { headers: { "Content-Type": "application/json" } }),
    ));
    const client = new ApiClient("https://api.example.test");
    const result = endpoint === "list" ? (await client.listProjects()).projects[0] :
      endpoint === "get" ? await client.getProject("project") :
      endpoint === "create" ? await client.createProject({ title: "Project" }) :
      await client.updateProject("project", { title: "Project" });
    expect(result).toMatchObject({ id: "project", creator_type: null, creator_id: null });
  });

  it.each(endpoints)("falls back on malformed %s responses", async (endpoint) => {
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async () =>
      new Response(JSON.stringify({ id: 42, projects: "invalid" }), { headers: { "Content-Type": "application/json" } }),
    ));
    const client = new ApiClient("https://api.example.test");
    if (endpoint === "list") {
      expect(await client.listProjects()).toEqual({ projects: [], total: 0 });
    } else {
      const result = endpoint === "get" ? await client.getProject("project") :
        endpoint === "create" ? await client.createProject({ title: "Project" }) :
        await client.updateProject("project", { title: "Project" });
      expect(result).toMatchObject({ id: "", creator_type: null, creator_id: null });
    }
  });
});
