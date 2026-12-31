"use client";

import * as React from "react";

import { ArrowRightIcon, CheckIcon, TriangleAlertIcon } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { t } from "@/i18n";
import { compareResponses, MAX_COMPARED_BODY_LINES } from "@/lib/repeater";
import { httpStatusTone } from "@/lib/status";
import { cn } from "@/lib/utils";

// Mirrors REPLAY_RESPONSE_LIMIT_BYTES in the replay endpoint.
const RESPONSE_BODY_LIMIT_MIB = 2;

function StatusBadge({ status }: { status: number }) {
  return (
    <Badge
      variant="secondary"
      className={cn("font-mono tabular-nums", status > 0 ? httpStatusTone(status) : "text-muted-foreground")}
    >
      {status > 0 ? status : "—"}
    </Badge>
  );
}

function headerValue(values: string[]): string {
  return values.length > 0 ? values.join("\n") : "—";
}

export function ResponseCompare({
  baselineRaw,
  replayRaw,
  baselineBinary = false,
  baselineTruncated = false,
  baselinePreviewOnly = false,
  replayTruncated = false,
}: {
  baselineRaw: string;
  replayRaw: string;
  baselineBinary?: boolean;
  baselineTruncated?: boolean;
  baselinePreviewOnly?: boolean;
  replayTruncated?: boolean;
}) {
  const comparison = React.useMemo(
    () =>
      compareResponses(baselineRaw, replayRaw, {
        baselineBinary,
        baselineTruncated,
        baselinePreviewOnly,
        replayTruncated,
      }),
    [baselineRaw, replayRaw, baselineBinary, baselineTruncated, baselinePreviewOnly, replayTruncated],
  );

  return (
    <div className="space-y-4">
      {comparison.identical ? (
        <div className="flex items-center gap-2 rounded-md border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-700 dark:text-emerald-400">
          <CheckIcon className="size-3.5" />
          {t("Identical responses")}
        </div>
      ) : null}

      {baselineBinary ? (
        <div className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-300">
          <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
          <span>{t("The baseline response body is binary; body comparison is unavailable.")}</span>
        </div>
      ) : null}
      {baselineTruncated ? (
        <div className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-300">
          <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
          <span>
            {t("The baseline response is larger than {size} MiB; the comparison uses only the first {size} MiB.", {
              size: RESPONSE_BODY_LIMIT_MIB,
            })}
          </span>
        </div>
      ) : null}
      {baselinePreviewOnly ? (
        <div className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-300">
          <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
          <span>{t("The baseline response is only a preview; the comparison may not cover the full response.")}</span>
        </div>
      ) : null}
      {replayTruncated ? (
        <div className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-300">
          <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
          <span>{t("The replayed response was truncated; the comparison may not cover the full response.")}</span>
        </div>
      ) : null}
      {comparison.lineLimitReached ? (
        <div className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-300">
          <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
          <span>
            {t("Comparison is limited to the first {count} lines of each body.", {
              count: MAX_COMPARED_BODY_LINES,
            })}
          </span>
        </div>
      ) : null}

      <div className="flex flex-wrap items-center gap-2 text-xs">
        <span className="font-medium">{t("Status")}</span>
        <StatusBadge status={comparison.baselineStatus} />
        <ArrowRightIcon className="size-3 text-muted-foreground" />
        <StatusBadge status={comparison.replayStatus} />
      </div>

      <section className="space-y-2">
        <h3 className="text-xs font-medium">{t("Response headers")}</h3>
        {comparison.headers.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t("No header changes")}</p>
        ) : (
          <div className="overflow-x-auto rounded-md border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("Header")}</TableHead>
                  <TableHead>{t("Original")}</TableHead>
                  <TableHead>{t("Replay")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {comparison.headers.map((change) => (
                  <TableRow key={change.name.toLowerCase()}>
                    <TableCell className="align-top font-mono text-xs">{change.name}</TableCell>
                    <TableCell
                      className={cn(
                        "whitespace-pre-wrap align-top break-all font-mono text-xs",
                        change.baseline.length === 0 && "text-muted-foreground",
                      )}
                    >
                      {headerValue(change.baseline)}
                    </TableCell>
                    <TableCell
                      className={cn(
                        "whitespace-pre-wrap align-top break-all font-mono text-xs",
                        change.replayed.length === 0 && "text-muted-foreground",
                      )}
                    >
                      {headerValue(change.replayed)}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
      </section>

      <section className="space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-xs font-medium">{t("Body")}</h3>
          {!comparison.bodySkipped && comparison.bodyChanged ? (
            <span className="font-mono text-[10px] tabular-nums">
              <span className="text-emerald-600 dark:text-emerald-400">+{comparison.addedLines}</span>{" "}
              <span className="text-red-600 dark:text-red-400">-{comparison.removedLines}</span>
            </span>
          ) : null}
        </div>
        {comparison.bodySkipped ? null : comparison.bodyChanged ? (
          <div
            className="max-h-[32rem] overflow-auto rounded-md border bg-background font-mono text-[11px] leading-5"
            dir="ltr"
          >
            {comparison.body.map((line, index) => (
              <div
                key={`${index}-${line.kind}`}
                className={cn(
                  "whitespace-pre-wrap break-all px-2",
                  line.kind === "added" && "bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
                  line.kind === "removed" && "bg-red-500/10 text-red-700 line-through dark:text-red-300",
                  line.kind === "same" && "text-muted-foreground",
                )}
              >
                <span className="inline-block w-4 select-none">
                  {line.kind === "added" ? "+" : line.kind === "removed" ? "-" : " "}
                </span>
                {line.text || " "}
              </div>
            ))}
          </div>
        ) : comparison.bodyTruncated ? null : (
          <p className="text-xs text-muted-foreground">{t("No body differences")}</p>
        )}
      </section>
    </div>
  );
}
