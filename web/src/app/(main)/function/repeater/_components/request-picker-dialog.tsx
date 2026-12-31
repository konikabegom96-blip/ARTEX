"use client";

import * as React from "react";

import { useQuery } from "@tanstack/react-query";
import { Loader2Icon, SearchIcon } from "lucide-react";

import { ReadErrorNotice } from "@/components/read-error-notice";
import { Badge } from "@/components/ui/badge";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { formatShortDateTime } from "@/lib/format";
import { queryKeys } from "@/lib/query/keys";
import { httpStatusTone } from "@/lib/status";
import type { TrafficExchange } from "@/lib/types";
import { cn } from "@/lib/utils";

export function RequestPickerDialog({
  open,
  onOpenChange,
  onPick,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onPick: (exchange: TrafficExchange) => void;
}) {
  const [search, setSearch] = React.useState("");
  const [debounced, setDebounced] = React.useState("");

  React.useEffect(() => {
    const timer = setTimeout(() => setDebounced(search.trim()), 250);
    return () => clearTimeout(timer);
  }, [search]);

  const listQuery = useQuery({
    queryKey: queryKeys.repeaterTraffic(debounced),
    queryFn: () => api.traffic(0, 50, "", "", debounced),
    enabled: open,
  });
  const traffic = listQuery.data;
  const exchanges = traffic?.exchanges ?? [];
  const total = traffic?.total ?? exchanges.length;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{t("Pick a captured request")}</DialogTitle>
          <DialogDescription>
            {t("Search recent traffic and choose a request to replay. Only text requests can be replayed.")}
          </DialogDescription>
        </DialogHeader>
        <div className="relative">
          <SearchIcon className="pointer-events-none absolute start-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            aria-label={t("Search captured requests")}
            placeholder={t("Search URL, host, or method")}
            className="ps-8 font-mono"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
          />
        </div>
        {listQuery.isError ? (
          <ReadErrorNotice error={listQuery.error} onRetry={() => void listQuery.refetch()} />
        ) : traffic && traffic.enabled === false ? (
          <div className="rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-300">
            {t("Traffic capture is disabled")}
          </div>
        ) : listQuery.isPending ? (
          <div className="flex items-center gap-2 py-8 text-xs text-muted-foreground">
            <Loader2Icon className="size-3.5 animate-spin" />
            {t("Loading…")}
          </div>
        ) : exchanges.length === 0 ? (
          <div className="rounded-md border border-dashed px-4 py-10 text-center text-xs text-muted-foreground">
            {t("No matching traffic.")}
          </div>
        ) : (
          <>
            <div className="max-h-[52vh] space-y-2 overflow-y-auto">
              {exchanges.map((exchange) => (
                <button
                  key={exchange.id}
                  type="button"
                  className="flex w-full items-start gap-2 rounded-md border p-2 text-left hover:bg-muted/40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                  onClick={() => onPick(exchange)}
                >
                  <Badge className="shrink-0 font-mono">{exchange.method}</Badge>
                  <span className="min-w-0 flex-1">
                    <span className="block break-all font-mono text-xs">{exchange.url}</span>
                    <span className="mt-0.5 block text-[10px] text-muted-foreground">
                      {formatShortDateTime(exchange.ts)} · {exchange.content_type}
                    </span>
                  </span>
                  <span className={cn("shrink-0 font-mono text-xs tabular-nums", httpStatusTone(exchange.status))}>
                    {exchange.status}
                  </span>
                </button>
              ))}
            </div>
            {total > exchanges.length ? (
              <p className="text-xs text-muted-foreground">
                {t("Showing the first {count} of {total} matching requests.", {
                  count: exchanges.length,
                  total,
                })}
              </p>
            ) : null}
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}
