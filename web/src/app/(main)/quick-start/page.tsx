"use client";

import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import {
  BookOpenCheckIcon,
  BookOpenIcon,
  BoxIcon,
  BrainCircuitIcon,
  CircleCheckIcon,
  CircleXIcon,
  CrosshairIcon,
  DatabaseIcon,
  FileCode2Icon,
  RefreshCwIcon,
  RocketIcon,
  Settings2Icon,
  ShieldAlertIcon,
  ShieldCheckIcon,
  TargetIcon,
} from "lucide-react";
import { ReadErrorNotice } from "@/components/read-error-notice";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { queryKeys } from "@/lib/query/keys";

function ReadinessSkeleton() {
  return (
    <div className="grid gap-4 lg:grid-cols-3">
      <Card className="space-y-4 p-4 lg:col-span-2">
        <Skeleton className="h-5 w-40" />
        <Skeleton className="h-4 w-full" />
        <Skeleton className="h-20 w-full" />
        <Skeleton className="h-20 w-full" />
        <Skeleton className="h-20 w-full" />
      </Card>
      <Card className="space-y-3 p-4">
        <Skeleton className="h-5 w-28" />
        <Skeleton className="h-8 w-full" />
        <Skeleton className="h-8 w-full" />
        <Skeleton className="h-8 w-full" />
      </Card>
    </div>
  );
}

export default function QuickStartPage() {
  const readiness = useQuery({
    queryKey: queryKeys.onboarding(),
    queryFn: () => api.onboarding(),
    retry: false,
  });
  const data = readiness.data;
  const sandboxDisabled = data ? !data.sandbox.required : false;
  const sandboxUsable = data ? data.sandbox.ready && !sandboxDisabled : false;
  const isolationDegraded = data?.isolation.mode === "degraded";

  return (
    <div className="flex min-h-0 flex-col gap-4">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="flex items-start gap-3">
          <div className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
            <RocketIcon className="size-5" />
          </div>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-xl font-semibold tracking-tight">{t("Quick Start")}</h1>
              {data ? (
                <Badge variant="outline" className="font-mono text-[10px]">
                  {data.version}
                </Badge>
              ) : null}
            </div>
            <p className="mt-1 max-w-3xl text-sm text-muted-foreground">
              {t("Check whether the panel has everything needed to run an authorized task.")}
            </p>
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => void readiness.refetch()} disabled={readiness.isFetching}>
            {readiness.isFetching ? <RefreshCwIcon className="animate-spin" /> : <RefreshCwIcon />}
            {t("Refresh")}
          </Button>
          <Button asChild variant="outline" size="sm">
            <Link href="/guide">
              <BookOpenCheckIcon />
              {t("Guide")}
            </Link>
          </Button>
        </div>
      </div>

      {readiness.isError ? <ReadErrorNotice error={readiness.error} onRetry={() => void readiness.refetch()} /> : null}

      {!data ? (
        readiness.isError ? null : (
          <ReadinessSkeleton />
        )
      ) : (
        <>
          <div className="grid gap-4 lg:grid-cols-3">
            <Card className="p-4 lg:col-span-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-sm font-semibold">{t("Setup readiness")}</h2>
                <Badge variant={data.ready ? "secondary" : "outline"}>
                  {data.ready ? t("Ready to run tasks") : t("Setup is incomplete")}
                </Badge>
              </div>
              <div
                className={
                  data.ready
                    ? "mt-3 flex items-center gap-3 rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3"
                    : "mt-3 flex items-center gap-3 rounded-lg border border-amber-500/30 bg-amber-500/10 p-3"
                }
              >
                {data.ready ? (
                  <CircleCheckIcon
                    aria-hidden="true"
                    className="size-5 shrink-0 text-emerald-600 dark:text-emerald-400"
                  />
                ) : (
                  <CircleXIcon aria-hidden="true" className="size-5 shrink-0 text-amber-700 dark:text-amber-300" />
                )}
                <span className="text-sm font-medium">
                  {data.ready ? t("Ready to run tasks") : t("Setup is incomplete")}
                </span>
              </div>

              <ul className="mt-4 space-y-3">
                <li className="rounded-lg border p-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="flex items-center gap-2 text-sm font-medium">
                      <BrainCircuitIcon aria-hidden="true" className="size-4 text-muted-foreground" />
                      {t("LLM")}
                    </span>
                    <Badge variant={data.llm_configured ? "secondary" : "outline"}>
                      {data.llm_configured ? t("Configured") : t("Not configured")}
                    </Badge>
                  </div>
                  {!data.llm_configured ? (
                    <p className="mt-2 text-xs leading-relaxed text-muted-foreground">{t("No available LLM config")}</p>
                  ) : null}
                  <Button asChild variant="outline" size="sm" className="mt-2">
                    <Link href="/system/llm">
                      <BrainCircuitIcon />
                      {t("Configure LLM")}
                    </Link>
                  </Button>
                </li>

                <li className="rounded-lg border p-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="flex items-center gap-2 text-sm font-medium">
                      <BoxIcon aria-hidden="true" className="size-4 text-muted-foreground" />
                      {t("Sandbox runner")}
                      <span className="font-mono text-[11px] font-normal text-muted-foreground">
                        {data.sandbox.mode || "—"}
                      </span>
                    </span>
                    <Badge variant={sandboxUsable ? "secondary" : "outline"}>
                      {sandboxUsable ? t("Available") : t("Unavailable")}
                    </Badge>
                  </div>
                  {!sandboxUsable && sandboxDisabled ? (
                    <p className="mt-2 text-xs leading-relaxed text-amber-800 dark:text-amber-200">
                      {t("Sandbox execution is disabled in this deployment. Do not run against untrusted targets.")}
                    </p>
                  ) : null}
                  {!sandboxUsable && !sandboxDisabled ? (
                    <p className="mt-2 text-xs leading-relaxed text-muted-foreground">
                      {t(
                        "The sandbox runner is currently unavailable. Check deployment logs or start a healthy artex-runner before creating tasks.",
                      )}
                    </p>
                  ) : null}
                  <Button asChild variant="outline" size="sm" className="mt-2">
                    <Link href="/system/settings">
                      <Settings2Icon />
                      {t("System Settings")}
                    </Link>
                  </Button>
                </li>

                <li className="rounded-lg border p-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="flex items-center gap-2 text-sm font-medium">
                      <ShieldAlertIcon aria-hidden="true" className="size-4 text-muted-foreground" />
                      {t("Agent isolation")}
                    </span>
                    <Badge variant={isolationDegraded ? "outline" : "secondary"}>
                      {isolationDegraded ? t("Unavailable") : t("Available")}
                    </Badge>
                  </div>
                  {isolationDegraded ? (
                    <p className="mt-2 text-xs leading-relaxed text-amber-800 dark:text-amber-200">
                      {t(
                        "Agent isolation is degraded: agent shells, tools and file tools run with the server's identity and may read its keys, config and database credentials.",
                      )}
                    </p>
                  ) : (
                    <p className="mt-2 flex items-center gap-1.5 text-xs text-muted-foreground">
                      <ShieldCheckIcon aria-hidden="true" className="size-3.5" />
                      {data.isolation.mode || "—"}
                    </p>
                  )}
                </li>
              </ul>
            </Card>

            <Card className="flex flex-col gap-2 p-4">
              <h2 className="text-sm font-semibold">{t("Next steps")}</h2>
              <Button asChild variant="outline" className="justify-start">
                <Link href="/system/llm">
                  <BrainCircuitIcon />
                  {t("Configure LLM")}
                </Link>
              </Button>
              <Button asChild variant="outline" className="justify-start">
                <Link href="/system/settings">
                  <Settings2Icon />
                  {t("System Settings")}
                </Link>
              </Button>
              <Button asChild variant="outline" className="justify-start">
                <Link href="/function/tasks">
                  <TargetIcon />
                  {t("Tasks")}
                </Link>
              </Button>
              <Button asChild variant="outline" className="justify-start">
                <Link href="/guide">
                  <BookOpenCheckIcon />
                  {t("Guide")}
                </Link>
              </Button>
            </Card>
          </div>

          <Card className="p-4">
            <h2 className="text-sm font-semibold">{t("Knowledge libraries")}</h2>
            <div className="mt-3 grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
              <Link
                href="/system/poc-kb"
                className="flex items-center gap-2 rounded-lg border p-3 text-sm font-medium transition-colors hover:bg-muted/50"
              >
                <BookOpenIcon aria-hidden="true" className="size-4 text-primary" />
                {t("POC Library")}
              </Link>
              <Link
                href="/system/cve-corpus"
                className="flex items-center gap-2 rounded-lg border p-3 text-sm font-medium transition-colors hover:bg-muted/50"
              >
                <DatabaseIcon aria-hidden="true" className="size-4 text-primary" />
                {t("CVE Corpus")}
              </Link>
              <Link
                href="/system/weapon-library"
                className="flex items-center gap-2 rounded-lg border p-3 text-sm font-medium transition-colors hover:bg-muted/50"
              >
                <CrosshairIcon aria-hidden="true" className="size-4 text-primary" />
                {t("Weapon Library")}
              </Link>
              <Link
                href="/system/nuclei-templates"
                className="flex items-center gap-2 rounded-lg border p-3 text-sm font-medium transition-colors hover:bg-muted/50"
              >
                <FileCode2Icon aria-hidden="true" className="size-4 text-primary" />
                {t("Nuclei Templates")}
              </Link>
            </div>
          </Card>
        </>
      )}
    </div>
  );
}
