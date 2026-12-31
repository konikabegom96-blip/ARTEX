"use client";

import * as React from "react";

import { useRouter, useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { SquarePenIcon } from "lucide-react";

import { ReadErrorNotice } from "@/components/read-error-notice";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { queryKeys } from "@/lib/query/keys";
import type { TrafficExchange } from "@/lib/types";

import { RequestPickerDialog } from "./_components/request-picker-dialog";
import { RepeaterWorkspace } from "./_components/repeater-workspace";
import { captureSourceFromDetail, loadEvidenceSource, type RepeaterSource } from "./_state/source";

function RepeaterPageInner() {
  const searchParams = useSearchParams();
  const router = useRouter();
  const [pickerOpen, setPickerOpen] = React.useState(false);

  const exchangeId = searchParams.get("exchange") ?? "";
  const findingId = searchParams.get("finding") ?? "";
  const bindingId = searchParams.get("binding") ?? "";
  const contextTask = searchParams.get("context_task") ?? undefined;
  const evidenceEnabled = !exchangeId && Boolean(findingId && bindingId);

  const captureQuery = useQuery({
    queryKey: queryKeys.trafficExchange(exchangeId || null),
    queryFn: () => api.trafficExchange(exchangeId),
    enabled: Boolean(exchangeId),
  });
  const evidenceQuery = useQuery({
    queryKey: queryKeys.repeaterEvidence(findingId, bindingId, contextTask),
    queryFn: () => loadEvidenceSource(findingId, bindingId, contextTask),
    enabled: evidenceEnabled,
  });

  const captureSource = React.useMemo(
    () => (captureQuery.data ? captureSourceFromDetail(captureQuery.data, exchangeId) : null),
    [captureQuery.data, exchangeId],
  );
  const source: RepeaterSource | null = captureSource ?? evidenceQuery.data ?? null;

  let loading = false;
  let error: Error | null = null;
  if (exchangeId) {
    loading = captureQuery.isPending;
    error = captureQuery.isError ? captureQuery.error : null;
  } else if (evidenceEnabled) {
    loading = evidenceQuery.isPending;
    error = evidenceQuery.isError ? evidenceQuery.error : null;
  }

  const retry = () => {
    if (exchangeId) void captureQuery.refetch();
    else if (evidenceEnabled) void evidenceQuery.refetch();
  };

  const pick = (exchange: TrafficExchange) => {
    setPickerOpen(false);
    router.replace(`/function/repeater?exchange=${encodeURIComponent(exchange.id)}`);
  };

  return (
    <div className="flex flex-1 flex-col gap-4 pb-6">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold tracking-tight">{t("Repeater")}</h1>
          <p className="text-sm text-muted-foreground">
            {t("Edit a captured request, send it again, and compare the new response with the baseline.")}
          </p>
        </div>
        <Button variant="outline" onClick={() => setPickerOpen(true)}>
          <SquarePenIcon />
          {t("Choose request")}
        </Button>
      </div>

      {loading ? (
        <Card className="space-y-4 p-4">
          <Skeleton className="h-8 w-1/2" />
          <div className="grid gap-4 lg:grid-cols-2">
            <Skeleton className="h-96 w-full" />
            <Skeleton className="h-96 w-full" />
          </div>
        </Card>
      ) : error ? (
        <Card className="p-4">
          <ReadErrorNotice error={error} onRetry={retry} />
        </Card>
      ) : (
        <RepeaterWorkspace source={source} onPick={() => setPickerOpen(true)} />
      )}

      <RequestPickerDialog open={pickerOpen} onOpenChange={setPickerOpen} onPick={pick} />
    </div>
  );
}

// useSearchParams must sit under a Suspense boundary for static export.
export default function RepeaterPage() {
  return (
    <React.Suspense
      fallback={
        <div className="flex flex-1 flex-col gap-4 pb-6">
          <Skeleton className="h-8 w-48" />
          <Skeleton className="h-40 w-full" />
        </div>
      }
    >
      <RepeaterPageInner />
    </React.Suspense>
  );
}
