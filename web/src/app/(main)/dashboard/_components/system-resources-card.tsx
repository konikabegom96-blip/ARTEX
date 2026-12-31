"use client";

import * as React from "react";

import { CpuIcon, GaugeIcon, HardDriveIcon, MemoryStickIcon } from "lucide-react";

import { Card } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { Skeleton } from "@/components/ui/skeleton";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { setVisibleInterval } from "@/lib/polling";
import type { SystemResources } from "@/lib/types";
import { cn } from "@/lib/utils";

const HISTORY_LENGTH = 12;
const POLL_MS = 5000;

type ResourceHistory = {
  cpu: number[];
  memory: number[];
  disk: number[];
};

function appendHistory(values: number[], next: number): number[] {
  return [...values, next].slice(-HISTORY_LENGTH);
}

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  const index = Math.min(units.length - 1, Math.floor(Math.log(bytes) / Math.log(1024)));
  const value = bytes / 1024 ** index;
  return `${value >= 10 || index === 0 ? value.toFixed(0) : value.toFixed(1)} ${units[index]}`;
}

function Sparkline({ values, color }: { values: number[]; color: string }) {
  if (values.length < 2) return <span aria-hidden="true" className="h-6 w-20" />;
  const width = 96;
  const height = 24;
  const pad = 2;
  const points = values
    .map((value, index) => {
      const x = (index / (values.length - 1)) * width;
      const bounded = Math.max(0, Math.min(100, value));
      const y = height - pad - (bounded / 100) * (height - pad * 2);
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(" ");
  return (
    <svg
      viewBox={`0 0 ${width} ${height}`}
      preserveAspectRatio="none"
      aria-hidden="true"
      className={cn("h-6 w-20 shrink-0 overflow-visible", color)}
    >
      <polyline
        fill="none"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
        points={points}
      />
    </svg>
  );
}

function MetricTile({
  icon: Icon,
  label,
  value,
  detail,
  percent,
  history,
  color,
}: {
  icon: React.ElementType;
  label: string;
  value: string;
  detail?: string;
  percent: number;
  history: number[];
  color: string;
}) {
  return (
    <div className="rounded-lg border bg-muted/20 p-3">
      <div className="flex items-center justify-between gap-2 text-[10px] text-muted-foreground">
        <span className="flex min-w-0 items-center gap-1.5">
          <Icon className="size-3" />
          {label}
        </span>
        <Sparkline values={history} color={color} />
      </div>
      <div className="mt-1 text-lg font-semibold tabular-nums">{value}</div>
      <Progress value={percent} className="mt-2 h-1" aria-label={label} />
      {detail ? <div className="mt-1 truncate text-[10px] text-muted-foreground">{detail}</div> : null}
    </div>
  );
}

export function SystemResourcesCard() {
  const [resources, setResources] = React.useState<SystemResources | null>(null);
  const [failed, setFailed] = React.useState(false);
  const [history, setHistory] = React.useState<ResourceHistory>({ cpu: [], memory: [], disk: [] });

  React.useEffect(() => {
    let live = true;
    const load = async () => {
      try {
        const next = await api.systemResources();
        if (!live) return;
        setResources(next);
        setFailed(false);
        if (next.host.available) {
          setHistory((previous) => ({
            cpu: appendHistory(previous.cpu, next.host.cpu_percent),
            memory: appendHistory(previous.memory, next.host.memory_percent),
            disk: appendHistory(previous.disk, next.host.disk_percent),
          }));
        }
      } catch {
        if (live) setFailed(true);
      }
    };
    void load();
    const stopPolling = setVisibleInterval(load, POLL_MS);
    return () => {
      live = false;
      stopPolling();
    };
  }, []);

  return (
    <Card className="p-4">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-xs font-semibold">
          <GaugeIcon className="size-3.5 text-muted-foreground" />
          {t("System resources")}
        </div>
        <span className="flex items-center gap-1.5 text-[10px] text-muted-foreground">
          <span className="size-1.5 animate-pulse rounded-full bg-emerald-400" />
          {t("Live")}
        </span>
      </div>

      {!resources ? (
        failed ? (
          <div className="py-4 text-center text-xs text-muted-foreground">{t("No data")}</div>
        ) : (
          <div aria-hidden="true" className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            {[0, 1, 2].map((i) => (
              <Skeleton key={i} className="h-24 w-full" />
            ))}
          </div>
        )
      ) : (
        <>
          {resources.host.available ? (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <MetricTile
                icon={CpuIcon}
                label={t("Host CPU")}
                value={`${resources.host.cpu_percent.toFixed(0)}%`}
                detail={`${resources.runtime.cpus} ${t("CPU cores")}`}
                percent={resources.host.cpu_percent}
                history={history.cpu}
                color="text-blue-400"
              />
              <MetricTile
                icon={MemoryStickIcon}
                label={t("Host memory")}
                value={`${resources.host.memory_percent.toFixed(0)}%`}
                detail={`${formatBytes(resources.host.memory_used_bytes)} / ${formatBytes(resources.host.memory_total_bytes)}`}
                percent={resources.host.memory_percent}
                history={history.memory}
                color="text-violet-400"
              />
              <MetricTile
                icon={HardDriveIcon}
                label={t("Host disk")}
                value={`${resources.host.disk_percent.toFixed(0)}%`}
                detail={`${formatBytes(resources.host.disk_used_bytes)} / ${formatBytes(resources.host.disk_total_bytes)}`}
                percent={resources.host.disk_percent}
                history={history.disk}
                color="text-emerald-400"
              />
            </div>
          ) : (
            <p className="rounded-lg border border-dashed px-3 py-3 text-xs text-muted-foreground">
              {t("Host metrics are unavailable on this platform")}
            </p>
          )}

          <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 border-t pt-3 text-[10px] text-muted-foreground">
            <span>
              {t("Go heap")}{" "}
              <span className="font-medium text-foreground">{formatBytes(resources.runtime.heap_alloc_bytes)}</span>
            </span>
            <span>
              {t("Goroutines")}{" "}
              <span className="font-medium text-foreground tabular-nums">{resources.runtime.goroutines}</span>
            </span>
            <span className="font-mono">
              {resources.runtime.go_version} · GOMAXPROCS {resources.runtime.gomaxprocs}
            </span>
          </div>
        </>
      )}
    </Card>
  );
}
