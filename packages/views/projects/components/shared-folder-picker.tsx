"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "@multica/core/api";
import { useAuthStore } from "@multica/core/auth";
import type { AgentRuntime } from "@multica/core/types";
import { Button } from "@multica/ui/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@multica/ui/components/ui/dialog";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@multica/ui/components/ui/select";
import { ArrowUp, ChevronRight, Folder, GitBranch, Monitor, RefreshCw } from "@multica/ui/icons";
import { useT } from "../../i18n/use-t";
import { buildRuntimeMachines } from "../../runtimes/components/runtime-machines";

const root = "/shared";

export function useSharedRuntimes(runtimes: AgentRuntime[]) {
  const userId = useAuthStore((state) => state.user?.id);
  return runtimes.filter((runtime) =>
    userId && runtime.owner_id === userId && runtime.daemon_id &&
    runtime.status === "online" && runtime.metadata?.shared_folders === true,
  );
}

export interface SharedFolder {
  path: string;
  label: string;
  daemonId: string;
  machine: string;
  isGitRepo: boolean;
}

export function SharedFolderPicker({ wsId, runtimes, onSelect, onClose }: {
  wsId: string;
  runtimes: AgentRuntime[];
  onSelect: (folder: SharedFolder) => void;
  onClose: () => void;
}) {
  const { t } = useT("projects");
  const { t: common } = useT("common");
  const machines = buildRuntimeMachines(runtimes, { now: Date.now() });
  const [machineId, setMachineId] = useState(machines[0]?.id);
  const [path, setPath] = useState(root);
  const machine = machines.find((item) => item.id === machineId);
  const runtime = machine?.runtimes[0];
  const query = useQuery({
    queryKey: ["shared-folders", wsId, runtime?.id, path],
    queryFn: ({ signal }) => api.listSharedFolders(wsId, runtime!.id, path, signal),
    enabled: !!runtime,
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  const folder = !query.isFetching && !query.isError ? query.data : undefined;
  const items = machines.map((item) => ({ value: item.id, label: item.title }));
  const machineLabel = t(($) => $.resources.shared_machine);

  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose(); }}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t(($) => $.resources.shared_folders)}</DialogTitle>
        </DialogHeader>
        <div className="space-y-1.5">
          <div className="text-caption font-medium text-muted-foreground">{machineLabel}</div>
          <Select items={items} value={machine?.id ?? null} onValueChange={(id) => {
            if (!id) return;
            setMachineId(id);
            setPath(root);
          }}>
            <SelectTrigger className="w-full" aria-label={machineLabel}>
              <Monitor className="size-4" />
              <SelectValue placeholder={machineLabel} />
            </SelectTrigger>
            <SelectContent>
              {items.map(({ value, label }) => <SelectItem key={value} value={value}>{label}</SelectItem>)}
            </SelectContent>
          </Select>
        </div>
        <div className="min-w-0 overflow-hidden rounded-lg border">
          <div className="flex items-center gap-2 border-b bg-muted/40 p-1.5">
            <Button variant="ghost" size="sm" disabled={path === root}
              aria-label={t(($) => $.resources.shared_up)}
              onClick={() => setPath(path.slice(0, path.lastIndexOf("/")))}>
              <ArrowUp />
            </Button>
            <span className="min-w-0 flex-1 break-all font-mono text-caption">{path}</span>
            {folder?.is_git_repo && <GitBranch className="size-4" aria-hidden />}
            <Button variant="ghost" size="sm" disabled={!runtime || query.isFetching}
              aria-label={t(($) => $.resources.shared_reload)} onClick={() => void query.refetch()}>
              <RefreshCw />
            </Button>
          </div>
          <div key={path} className="max-h-[32vh] min-h-32 overflow-y-auto p-1" aria-busy={query.isFetching}>
            {folder?.folders.length ? folder.folders.map((name) => (
              <Button key={name} variant="ghost" size="sm" className="w-full justify-start gap-2"
                onClick={() => setPath(`${path}/${name}`)}>
                <Folder className="text-muted-foreground" />
                <span className="flex-1 truncate text-left" title={name}>{name}</span>
                <ChevronRight className="text-muted-foreground" />
              </Button>
            )) : (
              <p role="status" className="px-3 py-10 text-center text-caption text-muted-foreground">
                {!runtime ? t(($) => $.resources.shared_offline)
                  : query.isFetching ? common(($) => $.loading)
                  : query.isError ? t(($) => $.resources.shared_failed)
                  : t(($) => $.resources.shared_empty)}
              </p>
            )}
          </div>
        </div>
        {folder && !folder.writable && <p className="text-caption text-warning">{t(($) => $.resources.shared_readonly)}</p>}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>{common(($) => $.cancel)}</Button>
          <Button disabled={!folder?.writable || !machine?.daemonId} onClick={() => {
            if (!folder?.writable || !machine?.daemonId) return;
            onSelect({ path, label: path.slice(path.lastIndexOf("/") + 1), daemonId: machine.daemonId,
              machine: machine.title, isGitRepo: folder.is_git_repo });
          }}>
            {t(($) => $.resources.shared_select)}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
