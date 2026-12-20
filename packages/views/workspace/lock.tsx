"use client";

import {
  createContext,
  useContext,
  useLayoutEffect,
  useRef,
  useState,
  type FormEvent,
  type ReactNode,
} from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { api, ApiError } from "@multica/core/api";
import { useAuthStore } from "@multica/core/auth";
import { paths } from "@multica/core/paths";
import type { Workspace } from "@multica/core/types";
import {
  grantWorkspaceAccess,
  leaveWorkspace,
  useWorkspaceLocked,
  watchWorkspaceActivity,
} from "@multica/core/workspace/lock";
import { memberListOptions, workspaceKeys, workspaceListOptions } from "@multica/core/workspace/queries";
import { Lock } from "@multica/ui/icons";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { useLogout } from "../auth/use-logout";
import { useT } from "../i18n";
import { useNavigation } from "../navigation";
import { DragStrip } from "../platform";
import { WorkspaceAvatar } from "./workspace-avatar";

const Locked = createContext(false);

export function useScreenLocked() {
  return useContext(Locked);
}

export function WorkspaceLockGate({
  workspace,
  children,
  detached = false,
}: {
  workspace?: Workspace;
  children: ReactNode;
  detached?: boolean;
}) {
  const locked = useWorkspaceLocked(workspace);
  const id = workspace?.id;
  const [opened, setOpened] = useState<string>();
  const lockOnSwitch = workspace?.lock?.lock_on_switch;
  useLayoutEffect(() => {
    if (!workspace || locked) return;
    setOpened(id);
    return watchWorkspaceActivity(workspace);
  }, [workspace, id, locked]);
  useLayoutEffect(() => {
    if (!id || !lockOnSwitch) return;
    return () => leaveWorkspace(id);
  }, [id, lockOnSwitch]);

  // Do not mount a protected route on entry. Once opened, keep its editors
  // alive behind the modal top layer so a timeout never destroys a draft.
  return (
    <Locked.Provider value={locked}>
      {(!locked || opened === id) && children}
      {locked && workspace && (
        <LockScreen key={`${id}:${workspace.lock?.version}`} workspace={workspace} detached={detached} />
      )}
    </Locked.Provider>
  );
}

function LockScreen({ workspace, detached }: { workspace: Workspace; detached: boolean }) {
  const { t } = useT("workspace");
  const dialog = useRef<HTMLDialogElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const qc = useQueryClient();
  const nav = useNavigation();
  const logout = useLogout();
  const userId = useAuthStore((s) => s.user?.id);
  const { data: members } = useQuery(memberListOptions(workspace.id));
  const owner = members?.some((m) => m.user_id === userId && m.role === "owner");
  // On a cold desktop open the tab router (and its socket) is not mounted yet.
  const { data: workspaces = [] } = useQuery({
    ...workspaceListOptions(),
    refetchOnWindowFocus: "always",
    refetchOnReconnect: "always",
  });
  const [mode, setMode] = useState<"password" | "recover" | "code" | "switch">("password");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);

  useLayoutEffect(() => {
    const el = dialog.current!;
    // showModal makes siblings (including portals and toasts) inert. Keep
    // keystrokes out of global command handlers, including Escape to dismiss.
    const contain = (event: KeyboardEvent) => {
      event.stopImmediatePropagation();
      if (event.key === "Escape") event.preventDefault();
    };
    window.addEventListener("keydown", contain, true);
    window.addEventListener("keyup", contain, true);
    el.showModal();
    document.title = workspace.name;
    return () => {
      el.close();
      window.removeEventListener("keydown", contain, true);
      window.removeEventListener("keyup", contain, true);
    };
  }, [workspace.name]);

  useLayoutEffect(() => {
    input.current?.focus();
  }, [mode, pending]);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (pending) return;
    const secret = input.current?.value ?? "";
    if (input.current) input.current.value = "";
    setPending(true);
    setError("");
    try {
      if (mode === "recover") {
        await api.sendWorkspaceRecoveryCode(workspace.id);
        setMode("code");
      } else if (mode === "code") {
        await api.disableWorkspaceLock(workspace.id, { code: secret.trim() });
        await qc.invalidateQueries({ queryKey: workspaceKeys.list() });
      } else {
        const { version } = await api.unlockWorkspace(workspace.id, secret);
        if (!dialog.current?.open) return;
        if (!grantWorkspaceAccess(workspace, version)) {
          await qc.invalidateQueries({ queryKey: workspaceKeys.list() });
          setError(t(($) => $.lock.failed));
        }
      }
    } catch (err) {
      const status = err instanceof ApiError ? err.status : 0;
      if (status === 409) await qc.invalidateQueries({ queryKey: workspaceKeys.list() });
      setError(
        status === 429
          ? t(($) => $.lock.limited)
          : status === 403
            ? t(($) => $.lock.wrong)
            : t(($) => $.lock.failed),
      );
    } finally {
      setPending(false);
    }
  }

  const label = mode === "code" ? t(($) => $.lock.code) : t(($) => $.lock.password);
  return (
    <dialog
      ref={dialog}
      aria-labelledby="workspace-lock-title"
      onCancel={(event) => event.preventDefault()}
      className="fixed inset-0 m-0 h-dvh max-h-none w-full max-w-none overflow-auto bg-background pt-[env(safe-area-inset-top)] pr-[env(safe-area-inset-right)] pb-[env(safe-area-inset-bottom)] pl-[env(safe-area-inset-left)] text-foreground backdrop:bg-background open:flex open:flex-col"
    >
      <DragStrip />
      <div className="m-auto flex w-full max-w-sm flex-col items-center gap-6 px-8 py-12">
        <div className="flex w-full flex-col items-center gap-2">
          <WorkspaceAvatar name={workspace.name} avatarUrl={workspace.avatar_url} size="lg" radius="lg" />
          <h1
            id="workspace-lock-title"
            className="max-w-full truncate text-display-sm font-semibold tracking-tight"
          >
            {workspace.name}
          </h1>
          <p className="flex items-center gap-1.5 text-body text-muted-foreground">
            <Lock className="size-3.5" />
            {t(($) => $.lock.title)}
          </p>
        </div>
        {mode === "switch" ? (
          <div className="flex w-full flex-col gap-1">
            {workspaces
              .filter((ws) => ws.id !== workspace.id)
              .map((ws) => (
                <Button
                  key={ws.id}
                  variant="ghost"
                  className="justify-start"
                  onClick={() => nav.push(paths.workspace(ws.slug).issues())}
                >
                  <WorkspaceAvatar name={ws.name} avatarUrl={ws.avatar_url} />
                  <span className="truncate">{ws.name}</span>
                </Button>
              ))}
          </div>
        ) : (
          <form className="flex w-full flex-col gap-3" onSubmit={submit}>
            {mode !== "password" && (
              <p className="text-center text-body text-muted-foreground">{t(($) => $.lock.recoveryHint)}</p>
            )}
            {mode === "code" && (
              <p role="status" className="text-center text-body">
                {t(($) => $.lock.sent)}
              </p>
            )}
            {mode !== "recover" && (
              <Input
                key={mode}
                ref={input}
                type={mode === "code" ? "text" : "password"}
                required
                disabled={pending}
                autoComplete={mode === "code" ? "one-time-code" : "off"}
                aria-label={label}
                placeholder={label}
                aria-invalid={!!error}
              />
            )}
            {error && (
              <p role="alert" className="text-body text-destructive">
                {error}
              </p>
            )}
            <Button
              type="submit"
              className="h-auto min-h-8 whitespace-normal"
              disabled={pending}
              aria-busy={pending}
            >
              {mode === "password"
                ? t(($) => $.lock.unlock)
                : mode === "recover"
                  ? t(($) => $.lock.sendCode)
                  : t(($) => $.lock.reset)}
            </Button>
          </form>
        )}
        <div className="flex flex-col items-center text-muted-foreground">
          {mode === "password" ? (
            <>
              {owner && (
                <Button
                  variant="ghost"
                  disabled={pending}
                  onClick={() => {
                    setError("");
                    setMode("recover");
                  }}
                >
                  {t(($) => $.lock.forgot)}
                </Button>
              )}
              {!detached && workspaces.length > 1 && (
                <Button variant="ghost" disabled={pending} onClick={() => setMode("switch")}>
                  {t(($) => $.lock.switchWorkspace)}
                </Button>
              )}
              {!detached && (
                <Button variant="ghost" disabled={pending} onClick={logout}>
                  {t(($) => $.lock.signOut)}
                </Button>
              )}
            </>
          ) : (
            <Button
              variant="ghost"
              disabled={pending}
              onClick={() => {
                setError("");
                setMode("password");
              }}
            >
              {t(($) => $.lock.back)}
            </Button>
          )}
        </div>
      </div>
    </dialog>
  );
}
