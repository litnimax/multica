"use client";

import { useState, type FormEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { api, ApiError } from "@multica/core/api";
import type { Workspace } from "@multica/core/types";
import { workspaceKeys } from "@multica/core/workspace/queries";
import { Button } from "@multica/ui/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@multica/ui/components/ui/dialog";
import { Input } from "@multica/ui/components/ui/input";
import { Label } from "@multica/ui/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@multica/ui/components/ui/select";
import { Switch } from "@multica/ui/components/ui/switch";
import { useT } from "../../i18n";
import { SettingsCard, SettingsRow, SettingsSection } from "./settings-layout";

const presets = [1, 5, 10, 15, 30, 60, 0];

export function WorkspaceLockSettings({ workspace }: { workspace: Workspace }) {
  const { t } = useT("settings");
  const { t: common } = useT("common");
  const queryClient = useQueryClient();
  const { lock } = workspace;
  const minutes = lock?.idle_timeout_minutes ?? 15;
  const [open, setOpen] = useState(false);
  const [disabling, setDisabling] = useState(false);
  const [saving, setSaving] = useState(false);
  const [timeout, setTimeoutValue] = useState("");
  const [onSwitch, setOnSwitch] = useState(true);
  const [error, setError] = useState("");
  const configure = lock ? t(($) => $.workspace_lock.edit) : t(($) => $.workspace_lock.enable);
  const disable = t(($) => $.workspace_lock.disable);
  const options = [
    ...presets.map((value) => ({
      value: String(value),
      label: value === 0 ? t(($) => $.workspace_lock.never) : t(($) => $.workspace_lock.minutes, { value }),
    })),
    { value: "custom", label: t(($) => $.workspace_lock.custom) },
  ];

  function showDialog(disableLock: boolean) {
    setDisabling(disableLock);
    setTimeoutValue(presets.includes(minutes) ? String(minutes) : "custom");
    setOnSwitch(lock?.lock_on_switch ?? true);
    setError("");
    setOpen(true);
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (saving) return;
    // Keep passwords in the form only, never in React state or mutation variables.
    const form = event.currentTarget;
    const data = new FormData(form);
    const current_password = String(data.get("current_password") ?? "");
    const password = String(data.get("password") ?? "");
    if (!disabling) {
      const bytes = new TextEncoder().encode(password).length;
      if ((!lock || password) && (bytes < 4 || bytes > 72)) {
        setError(t(($) => $.workspace_lock.length));
        return;
      }
      if (password !== data.get("confirm")) {
        setError(t(($) => $.workspace_lock.mismatch));
        return;
      }
    }
    setError("");
    setSaving(true);
    try {
      if (disabling) {
        await api.disableWorkspaceLock(workspace.id, { current_password });
      } else {
        await api.setWorkspaceLock(workspace.id, {
          current_password,
          password,
          idle_timeout_minutes: Number(timeout === "custom" ? data.get("minutes") : timeout),
          lock_on_switch: onSwitch,
        });
      }
      form.reset();
      setOpen(false);
      toast.success(t(($) => $.auto_save.toast_saved));
      await queryClient.invalidateQueries({ queryKey: workspaceKeys.list() });
    } catch (err) {
      const status = err instanceof ApiError ? err.status : undefined;
      setError(
        status === 403 && lock
          ? t(($) => $.workspace_lock.incorrect)
          : status === 429
            ? t(($) => $.workspace_lock.throttled)
            : t(($) => $.workspace.toast_save_failed),
      );
    } finally {
      setSaving(false);
    }
  }

  return (
    <SettingsSection anchor="workspace-lock" title={t(($) => $.workspace_lock.title)}>
      <SettingsCard>
        <SettingsRow label={t(($) => $.workspace_lock.shared)} description={t(($) => $.workspace_lock.scope)}>
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" size="sm" disabled={saving} onClick={() => showDialog(false)}>
              {configure}
            </Button>
            {lock && (
              <Button variant="outline" size="sm" disabled={saving} onClick={() => showDialog(true)}>
                {disable}
              </Button>
            )}
          </div>
        </SettingsRow>
      </SettingsCard>
      <Dialog
        open={open}
        onOpenChange={(next) => {
          if (!saving) setOpen(next);
        }}
      >
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{disabling ? disable : configure}</DialogTitle>
            <DialogDescription>{t(($) => $.workspace_lock.scope)}</DialogDescription>
          </DialogHeader>
          <form onSubmit={submit} className="space-y-4">
            {lock && (
              <div className="space-y-1.5">
                <Label htmlFor="lock-current">{t(($) => $.workspace_lock.current)}</Label>
                <Input
                  id="lock-current"
                  type="password"
                  name="current_password"
                  autoComplete="current-password"
                  required
                  disabled={saving}
                />
              </div>
            )}
            {!disabling && (
              <>
                <div className="space-y-1.5">
                  <Label htmlFor="lock-password">{t(($) => $.workspace_lock.password)}</Label>
                  <Input
                    id="lock-password"
                    type="password"
                    name="password"
                    autoComplete="new-password"
                    required={!lock}
                    disabled={saving}
                    aria-describedby="lock-hint"
                  />
                  <p id="lock-hint" className="text-caption text-muted-foreground">
                    {t(($) => $.workspace_lock.length)} {lock && t(($) => $.workspace_lock.keep)}
                  </p>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="lock-confirm">{t(($) => $.workspace_lock.confirm)}</Label>
                  <Input
                    id="lock-confirm"
                    type="password"
                    name="confirm"
                    autoComplete="new-password"
                    required={!lock}
                    disabled={saving}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="lock-idle">{t(($) => $.workspace_lock.idle)}</Label>
                  <div className="flex gap-2">
                    <Select
                      items={options}
                      value={timeout}
                      onValueChange={(value) => {
                        if (value) setTimeoutValue(value);
                      }}
                      disabled={saving}
                    >
                      <SelectTrigger id="lock-idle" className="flex-1">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {options.map(({ value, label }) => (
                          <SelectItem key={value} value={value}>
                            {label}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    {timeout === "custom" && (
                      <Input
                        type="number"
                        name="minutes"
                        min={1}
                        max={1440}
                        required
                        disabled={saving}
                        defaultValue={minutes || 15}
                        className="w-24"
                        aria-label={t(($) => $.workspace_lock.custom)}
                      />
                    )}
                  </div>
                </div>
                <div className="flex items-center justify-between gap-3">
                  <Label htmlFor="lock-switch">{t(($) => $.workspace_lock.switch)}</Label>
                  <Switch
                    id="lock-switch"
                    checked={onSwitch}
                    onCheckedChange={setOnSwitch}
                    disabled={saving}
                  />
                </div>
              </>
            )}
            {error && (
              <p role="alert" className="text-body text-destructive">
                {error}
              </p>
            )}
            <DialogFooter>
              <Button type="button" variant="outline" disabled={saving} onClick={() => setOpen(false)}>
                {common(($) => $.cancel)}
              </Button>
              <Button type="submit" variant={disabling ? "destructive" : "default"} disabled={saving}>
                {saving ? t(($) => $.auto_save.saving) : disabling ? disable : common(($) => $.save)}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </SettingsSection>
  );
}
