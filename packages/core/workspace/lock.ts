import { create } from "zustand";
import type { Workspace } from "../types";

type Grant = { version: string; expiresAt: number };
const grants = create<Record<string, Grant>>(() => ({}));

export function useWorkspaceLocked(workspace?: Workspace) {
  return grants((state) => !!workspace?.lock && !valid(state[workspace.id], workspace.lock.version));
}

function valid(grant: Grant | undefined, version: string) {
  return grant?.version === version && grant.expiresAt > Date.now();
}

export function grantWorkspaceAccess(workspace: Workspace, version: string) {
  if (!version || version !== workspace.lock?.version) return false;
  const minutes = workspace.lock.idle_timeout_minutes;
  grants.setState({
    [workspace.id]: { version, expiresAt: minutes ? Date.now() + minutes * 60_000 : Infinity },
  });
  return true;
}

function revoke(id: string) {
  if (!grants.getState()[id]) return;
  const next = { ...grants.getState() };
  delete next[id];
  grants.setState(next, true);
}

let channel: BroadcastChannel | undefined;

export function watchWorkspaceLocks() {
  if (typeof BroadcastChannel === "undefined") return;
  channel = new BroadcastChannel("multica:workspace-lock");
  channel.onmessage = ({ data }) => {
    if (typeof data === "string") revoke(data);
  };
  return () => {
    channel?.close();
    channel = undefined;
  };
}

export function lockWorkspace(id: string) {
  revoke(id);
  channel?.postMessage(id);
}

export function clearWorkspaceGrants() {
  grants.setState({}, true);
}

// A suspended tab may receive input before its delayed timeout fires. Always
// compare the wall clock first, even on the first keystroke after waking up.
export function watchWorkspaceActivity(workspace: Workspace) {
  const { id, lock } = workspace;
  if (!lock) return;
  let timer: ReturnType<typeof setTimeout>;
  let lastMove = 0;
  function check(event?: Event) {
    const grant = grants.getState()[id];
    if (!grant || grant.expiresAt <= Date.now()) {
      revoke(id);
      event?.preventDefault();
      event?.stopImmediatePropagation();
      return;
    }
    if (
      event instanceof KeyboardEvent &&
      (event.metaKey || event.ctrlKey) &&
      event.shiftKey &&
      event.code === "KeyL"
    ) {
      event.preventDefault();
      event.stopImmediatePropagation();
      lockWorkspace(id);
      return;
    }
    if (grant.expiresAt === Infinity) return;
    if (event?.isTrusted && !document.hidden && inputs.includes(event.type)) {
      if (event.type === "pointermove" && Date.now() - lastMove < 500) return;
      lastMove = Date.now();
      grantWorkspaceAccess(workspace, grant.version);
    }
    clearTimeout(timer);
    timer = setTimeout(check, grants.getState()[id]!.expiresAt - Date.now());
  }
  const inputs = ["keydown", "pointerdown", "pointermove", "wheel", "touchstart"];
  const events = [...inputs, "focus", "pageshow", "visibilitychange", "resume"];
  for (const name of events) window.addEventListener(name, check, true);
  check();
  return () => {
    clearTimeout(timer);
    for (const name of events) window.removeEventListener(name, check, true);
  };
}

export { revoke as leaveWorkspace };
