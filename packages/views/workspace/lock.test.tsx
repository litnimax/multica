import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { api, ApiError } from "@multica/core/api";
import type { Workspace } from "@multica/core/types";
import { clearWorkspaceGrants, lockWorkspace } from "@multica/core/workspace/lock";
import { renderWithI18n } from "../test/i18n";
import { WorkspaceLockGate } from "./lock";

vi.mock("@multica/core/api", async (original) => ({
  ...(await original<typeof import("@multica/core/api")>()),
  api: {
    getBaseUrl: () => "",
    unlockWorkspace: vi.fn(),
    listMembers: async () => [],
    listWorkspaces: async () => [],
  },
}));
vi.mock("@multica/core/auth", () => ({ useAuthStore: () => "user" }));
vi.mock("../auth/use-logout", () => ({ useLogout: () => vi.fn() }));
vi.mock("../navigation", () => ({ useNavigation: () => ({}) }));

const policy = { version: "v1", idle_timeout_minutes: 1, lock_on_switch: true };
const workspace: Workspace = {
  id: "one",
  name: "One",
  slug: "one",
  description: null,
  context: null,
  repos: [],
  settings: {},
  issue_prefix: "ONE",
  avatar_url: null,
  created_at: "",
  updated_at: "",
  lock: policy,
};
const qc = new QueryClient();
function page(ws: Workspace) {
  return (
    <QueryClientProvider client={qc}>
      <WorkspaceLockGate workspace={ws}>
        <textarea aria-label="Draft" />
      </WorkspaceLockGate>
    </QueryClientProvider>
  );
}

beforeEach(() => {
  vi.useFakeTimers();
  vi.mocked(api.unlockWorkspace).mockResolvedValue({ version: "v1" });
  // jsdom does not implement the browser modal top layer.
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
  };
});

afterEach(() => {
  clearWorkspaceGrants();
  qc.clear();
  vi.useRealTimers();
});

async function submit() {
  fireEvent.change(screen.getByLabelText("Workspace password"), { target: { value: "test" } });
  await act(async () => {
    fireEvent.click(screen.getByText("Unlock"));
  });
}

it("does not mount the page until verification, then preserves the draft across idle lock", async () => {
  renderWithI18n(page(workspace));
  expect(screen.queryByLabelText("Draft")).toBeNull();
  vi.mocked(api.unlockWorkspace).mockRejectedValueOnce(new ApiError("wrong", 403, "Forbidden"));
  await submit();
  expect(screen.getByRole("alert").textContent).toContain("Incorrect password");
  expect(screen.queryByLabelText("Draft")).toBeNull();
  await submit();
  fireEvent.change(screen.getByLabelText("Draft"), { target: { value: "unsent" } });
  act(() => {
    vi.advanceTimersByTime(59_999);
  });
  expect(screen.queryByRole("dialog")).toBeNull();
  act(() => {
    vi.advanceTimersByTime(1);
  });
  expect(screen.getByRole("dialog")).toBeTruthy();
  await submit();
  expect(screen.getByDisplayValue("unsent")).toBeTruthy();
});

it("checks elapsed wall time before accepting the first key after sleep", async () => {
  renderWithI18n(page(workspace));
  await submit();
  vi.setSystemTime(Date.now() + 61_000);
  expect(fireEvent.keyDown(window, { key: "x" })).toBe(false);
  expect(screen.getByRole("dialog")).toBeTruthy();
});

it("locks on switch and rejects stale password versions", async () => {
  const view = renderWithI18n(page(workspace));
  await submit();
  view.rerender(page({ ...workspace, id: "two", lock: null }));
  view.rerender(page(workspace));
  expect(screen.getByRole("dialog")).toBeTruthy();
  await submit();
  view.rerender(page({ ...workspace, lock: { ...policy, version: "v2" } }));
  await submit();
  expect(screen.getByRole("dialog")).toBeTruthy();
});

it("respects both opt-outs without disabling manual lock", async () => {
  const ws = { ...workspace, lock: { ...policy, idle_timeout_minutes: 0, lock_on_switch: false } };
  const view = renderWithI18n(page(ws));
  await submit();
  view.rerender(page({ ...workspace, id: "two", lock: null }));
  act(() => {
    vi.advanceTimersByTime(86_400_000);
  });
  view.rerender(page(ws));
  expect(screen.queryByRole("dialog")).toBeNull();
  act(() => lockWorkspace(ws.id));
  expect(screen.getByRole("dialog")).toBeTruthy();
});
