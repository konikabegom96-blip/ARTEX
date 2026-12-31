"use client";

import * as React from "react";
import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import { CircleCheckIcon, Loader2Icon, RocketIcon, TriangleAlertIcon } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { queryKeys } from "@/lib/query/keys";
import { initialCreateTaskForm } from "../_state/create-task-sheet.reducer";
import { ensureQuickTaskGoal, normalizeQuickTaskTarget } from "../_state/quick-task";

export function QuickTaskDialog({ onCreated }: { onCreated: () => void }) {
  const [open, setOpen] = React.useState(false);
  const [website, setWebsite] = React.useState("");
  const [creating, setCreating] = React.useState(false);
  const [formError, setFormError] = React.useState("");
  const readiness = useQuery({
    queryKey: queryKeys.onboarding(),
    queryFn: () => api.onboarding(),
    enabled: open,
    retry: false,
  });
  const ready = readiness.data?.ready === true;
  const canSubmit = ready && !creating && website.trim() !== "";

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen && creating) return;
    if (!nextOpen) setFormError("");
    setOpen(nextOpen);
  };

  async function createQuickTask(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (creating) return;
    const normalized = normalizeQuickTaskTarget(website);
    if (!normalized) {
      setFormError(t("Enter a valid http or https website."));
      return;
    }
    if (!ready) return;

    const defaults = initialCreateTaskForm;
    const timeoutSeconds = Math.max(0, Math.floor(Number(defaults.timeoutMin) || 0)) * 60;
    const heartbeatSeconds = Math.max(10, Math.floor(Number(defaults.heartbeatMin) || 10)) * 60;
    const description = t(
      "Quick authorized security assessment of {target}. Only test this target and explicitly approved assets. Stay within the task scope and follow approval requests.",
      { target: normalized.url },
    );
    const goal = ensureQuickTaskGoal(
      t(
        "Assess the authorized target {target} for security weaknesses. Confirm reachability, discover exposed attack surfaces, validate findings with reproducible evidence, prioritize them by risk, and provide remediation guidance. Do not perform destructive actions, denial of service, data exfiltration, credential theft, or testing outside the configured scope.",
        { target: normalized.url },
      ),
    );

    setCreating(true);
    setFormError("");
    try {
      await api.createTask({
        name: t("Quick task - {target}", { target: normalized.host }),
        description,
        goal,
        llmProfileIds: defaults.llmProfileIDs.map(Number),
        llmRotate: defaults.llmRotate,
        sourceTaskIds: defaults.sourceTaskIDs,
        companyIds: defaults.companyIDs,
        timeoutSeconds,
        seedFirstIntent: defaults.seedFirstIntent,
        planHeartbeatSeconds: heartbeatSeconds,
        coverageEnabled: defaults.coverageEnabled,
        taskMode: defaults.taskMode === "goal" ? undefined : defaults.taskMode,
        workerMemoryProfile: defaults.workerMemoryProfile,
        coverageProfile: defaults.taskMode === "coverage" ? defaults.coverageProfile : undefined,
        // The submitted website is the intended scope, so keep the approval
        // gate on instead of relying on the "auto" scope-derived default.
        targetGate: true,
        turbo: defaults.turbo,
        interceptRules: defaults.interceptRules,
        credentials: defaults.credentials,
      });
      toast.success(t("Task created"));
      setWebsite("");
      setOpen(false);
      onCreated();
    } catch (error) {
      setFormError(
        t("Create failed: {error}", {
          error: error instanceof Error ? error.message : String(error),
        }),
      );
    } finally {
      setCreating(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm">
          <RocketIcon data-icon="inline-start" />
          {t("Quick task")}
        </Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t("Quick task")}</DialogTitle>
          <DialogDescription>
            {t(
              "Enter a website. ARTEX fills the task name, description and goal, keeps the target approval gate enabled, and otherwise uses the New task defaults.",
            )}
          </DialogDescription>
        </DialogHeader>
        <form className="grid gap-4" onSubmit={(event) => void createQuickTask(event)}>
          <div className="grid gap-2">
            <Label htmlFor="quick-task-website">{t("Website")}</Label>
            <Input
              id="quick-task-website"
              value={website}
              onChange={(event) => {
                setWebsite(event.target.value);
                if (formError) setFormError("");
              }}
              placeholder="https://example.com"
              autoComplete="url"
              inputMode="url"
              spellCheck={false}
              maxLength={2048}
              disabled={creating}
              autoFocus
              aria-invalid={Boolean(formError)}
            />
          </div>

          {readiness.isLoading ? (
            <p className="flex items-center gap-2 text-xs text-muted-foreground">
              <Loader2Icon aria-hidden="true" className="size-3.5 animate-spin" />
              {t("Loading…")}
            </p>
          ) : readiness.isError ? (
            <div className="flex items-center justify-between gap-2 rounded-lg border border-destructive/30 p-3 text-xs text-destructive">
              <span className="break-words">
                {t("Load failed: {error}", { error: readiness.error?.message ?? "" })}
              </span>
              <Button type="button" variant="outline" size="sm" onClick={() => void readiness.refetch()}>
                {t("Retry")}
              </Button>
            </div>
          ) : readiness.data?.ready ? (
            <div className="flex items-center gap-2 rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs text-emerald-800 dark:text-emerald-200">
              <CircleCheckIcon aria-hidden="true" className="size-4 shrink-0" />
              <span>{t("Ready to run tasks")}</span>
            </div>
          ) : readiness.data ? (
            <div className="flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs leading-relaxed text-amber-900 dark:text-amber-200">
              <TriangleAlertIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
              <div className="min-w-0 space-y-1">
                <p className="font-medium">{t("Setup is incomplete")}</p>
                {!readiness.data.llm_configured ? <p>{t("No available LLM config")}</p> : null}
                {!readiness.data.sandbox.ready ? (
                  <p>
                    {t(
                      "The sandbox runner is currently unavailable. Check deployment logs or start a healthy artex-runner before creating tasks.",
                    )}
                  </p>
                ) : null}
                {!readiness.data.sandbox.required ? (
                  <p>{t("Sandbox execution is disabled in this deployment. Do not run against untrusted targets.")}</p>
                ) : null}
                <p>
                  <Link href="/quick-start" className="font-medium underline underline-offset-2">
                    {t("Quick Start")}
                  </Link>
                </p>
              </div>
            </div>
          ) : null}

          {formError ? (
            <p role="alert" className="break-words text-xs text-destructive">
              {formError}
            </p>
          ) : null}

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => handleOpenChange(false)} disabled={creating}>
              {t("Cancel")}
            </Button>
            <Button type="submit" disabled={!canSubmit}>
              {creating ? <Loader2Icon className="animate-spin" /> : <RocketIcon />}
              {t("Create quick task")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
