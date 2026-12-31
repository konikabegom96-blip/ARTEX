"use client";

import * as React from "react";

import Link from "next/link";

import {
  ArrowUpRightIcon,
  Loader2Icon,
  PlusIcon,
  Repeat2Icon,
  SearchIcon,
  SendIcon,
  TriangleAlertIcon,
  XIcon,
} from "lucide-react";

import { HttpCodeBlock } from "@/components/http-code-block";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { ApiError, api } from "@/lib/api";
import { formatShortDateTime } from "@/lib/format";
import { parseRawResponse, requestInit } from "@/lib/repeater";
import { splitReplayHeaders } from "@/lib/replay";
import { httpStatusTone } from "@/lib/status";
import type { TrafficReplayHeader, TrafficReplayResult } from "@/lib/types";
import { cn } from "@/lib/utils";

import type { RepeaterSource } from "../_state/source";
import { ResponseCompare } from "./response-compare";

const METHODS = ["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"];
const REQUEST_BODY_LIMIT_MIB = 8;

type HeaderRow = TrafficReplayHeader & { key: number };

type RepeaterForm = {
  method: string;
  url: string;
  rows: HeaderRow[];
  body: string;
  applyRules: boolean;
  // Headers of the recorded request that the server would not send.
  dropped: string[];
  binary: boolean;
  bodyPreviewOnly: boolean;
  requestTooLarge: boolean;
};

let rowKey = 0;

const toRows = (headers: TrafficReplayHeader[]): HeaderRow[] => headers.map((header) => ({ ...header, key: ++rowKey }));

function initialForm(source: RepeaterSource): RepeaterForm {
  const parsed = requestInit(source.requestRaw, source.method);
  return {
    method: source.method || parsed.method,
    url: source.url,
    rows: toRows(parsed.headers),
    body: parsed.body,
    applyRules: false,
    dropped: parsed.dropped,
    binary: Boolean(source.binaryRequest) || parsed.binary,
    bodyPreviewOnly: parsed.bodyPreviewOnly,
    requestTooLarge: Boolean(source.requestTooLarge),
  };
}

const ERROR_TITLES: Record<number, string> = {
  400: t("Invalid request"),
  413: t("Request body too large"),
  502: t("Proxy or upstream error"),
  503: t("Traffic capture is disabled"),
  504: t("Timed out"),
};

function describeError(e: unknown): { title: string; message: string } {
  const message = e instanceof Error ? e.message : String(e);
  if (!(e instanceof ApiError)) return { title: t("Replay failed"), message };
  return { title: ERROR_TITLES[e.status] ?? t("Replay failed ({status})", { status: e.status }), message };
}

function findingHref(id: string, contextTask?: string): string {
  const params = new URLSearchParams({ id });
  if (contextTask) {
    params.set("context_task", contextTask);
    params.set("from_task", contextTask);
  }
  return `/function/findings/detail?${params.toString()}`;
}

function WarningNote({ children }: { children: React.ReactNode }) {
  return (
    <div className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-300">
      <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
      <span>{children}</span>
    </div>
  );
}

function Hint({ children }: { children: React.ReactNode }) {
  return (
    <div className="rounded-md border border-dashed px-4 py-10 text-center text-xs text-muted-foreground">
      {children}
    </div>
  );
}

function EmptyRepeater({ onPick }: { onPick: () => void }) {
  return (
    <Card className="flex flex-col items-center justify-center gap-3 border-dashed p-10 text-center">
      <div className="flex size-10 items-center justify-center rounded-full bg-muted text-muted-foreground">
        <Repeat2Icon className="size-5" />
      </div>
      <div className="max-w-md space-y-1">
        <h2 className="text-sm font-semibold">{t("No request selected")}</h2>
        <p className="text-xs text-muted-foreground">
          {t("Choose a recorded request to edit and replay. You can also open one from a finding's linked traffic.")}
        </p>
      </div>
      <Button variant="outline" onClick={onPick}>
        <SearchIcon />
        {t("Choose request")}
      </Button>
    </Card>
  );
}

function ResponseHeaders({ headers }: { headers: { name: string; value: string; position: number }[] }) {
  if (headers.length === 0) return null;
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>{t("Header")}</TableHead>
          <TableHead>{t("Value")}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {headers.map((header) => (
          <TableRow key={header.position}>
            <TableCell className="align-top font-mono text-xs">{header.name}</TableCell>
            <TableCell className="whitespace-normal break-all font-mono text-xs">{header.value}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function LatestReplayResult({ result }: { result: TrafficReplayResult }) {
  // Repeated headers (Set-Cookie) share a name, so each keeps its original
  // position as key.
  const headers = result.headers
    .map((header, position) => ({ ...header, position }))
    .sort((a, b) => a.name.toLowerCase().localeCompare(b.name.toLowerCase()));
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2 text-xs">
        <Badge variant="secondary" className={cn("font-mono tabular-nums", httpStatusTone(result.status))}>
          {result.status}
        </Badge>
        <span className="text-muted-foreground tabular-nums">{result.duration_ms} ms</span>
        {result.truncated ? <Badge variant="outline">{t("truncated")}</Badge> : null}
        {result.recorded ? null : <Badge variant="outline">{t("Not recorded")}</Badge>}
      </div>
      {result.recorded ? null : (
        <WarningNote>{t("Passthrough host: the response is shown here but was not recorded.")}</WarningNote>
      )}
      <ResponseHeaders headers={headers} />
      <div className="-mx-4">
        <HttpCodeBlock raw={result.raw} />
      </div>
    </div>
  );
}

export function RepeaterWorkspace({ source, onPick }: { source: RepeaterSource | null; onPick: () => void }) {
  if (!source) return <EmptyRepeater onPick={onPick} />;
  return <RepeaterEditor key={source.key} source={source} />;
}

function RepeaterEditor({ source }: { source: RepeaterSource }) {
  const [form, setForm] = React.useState<RepeaterForm>(() => initialForm(source));
  const [sending, setSending] = React.useState(false);
  const [result, setResult] = React.useState<TrafficReplayResult | null>(null);
  const [error, setError] = React.useState<{ title: string; message: string } | null>(null);
  const [responseTab, setResponseTab] = React.useState("original");
  const generation = React.useRef(0);
  const methodListId = React.useId();
  const applyRulesId = React.useId();

  React.useEffect(() => {
    return () => {
      generation.current++;
    };
  }, []);

  const baseline = React.useMemo(() => parseRawResponse(source.baselineResponseRaw), [source.baselineResponseRaw]);
  const baselineStatus = baseline.status || source.responseStatus || 0;
  const capturedAt = source.capturedAt ? formatShortDateTime(source.capturedAt * 1000) : "";
  const originHref =
    source.origin === "capture"
      ? "/function/traffic"
      : source.findingId
        ? findingHref(source.findingId, source.contextTask)
        : "";
  const originLabel = source.origin === "capture" ? t("Open traffic") : t("Open finding");

  const update = (patch: Partial<RepeaterForm>) => setForm((current) => ({ ...current, ...patch }));
  const updateRow = (key: number, patch: Partial<TrafficReplayHeader>) =>
    setForm((current) => ({
      ...current,
      rows: current.rows.map((row) => (row.key === key ? { ...row, ...patch } : row)),
    }));

  // Rows the user typed that the server would not send either.
  const ignored = new Set(splitReplayHeaders(form.rows).notSent.map((name) => name.toLowerCase()));

  const send = () => {
    const currentGeneration = ++generation.current;
    setSending(true);
    setError(null);
    setResult(null);
    setResponseTab("replay");
    api
      .trafficReplay({
        method: form.method.trim(),
        url: form.url.trim(),
        headers: splitReplayHeaders(form.rows).sent,
        body: form.body,
        body_base64: false,
        apply_rules: form.applyRules,
      })
      .then((response) => {
        if (currentGeneration !== generation.current) return;
        setResult(response);
      })
      .catch((cause: unknown) => {
        if (currentGeneration === generation.current) setError(describeError(cause));
      })
      .finally(() => {
        if (currentGeneration === generation.current) setSending(false);
      });
  };

  const canSend =
    !sending &&
    !form.binary &&
    !form.bodyPreviewOnly &&
    !form.requestTooLarge &&
    !source.streamKind &&
    form.method.trim() !== "" &&
    form.url.trim() !== "";

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2 rounded-md border bg-muted/20 px-3 py-2 text-xs">
        <Badge variant="secondary">{source.origin === "capture" ? t("Captured traffic") : t("Finding evidence")}</Badge>
        <span className="min-w-0 break-all font-mono">
          {source.method} {source.url}
        </span>
        {capturedAt ? <span className="text-muted-foreground">{capturedAt}</span> : null}
        {originHref ? (
          <Button asChild variant="ghost" size="sm" className="ms-auto">
            <Link href={originHref}>
              {originLabel}
              <ArrowUpRightIcon />
            </Link>
          </Button>
        ) : null}
      </div>

      <div className="grid min-w-0 grid-cols-1 gap-4 lg:grid-cols-2">
        <Card className="min-w-0 p-4">
          <h2 className="mb-3 text-sm font-semibold">{t("Request")}</h2>
          <div className="space-y-4">
            {source.streamKind ? <WarningNote>{t("stream replay is not supported")}</WarningNote> : null}

            <div className="flex gap-2">
              <Input
                aria-label={t("Method")}
                lang="en"
                className="w-32 font-mono uppercase"
                list={methodListId}
                value={form.method}
                onChange={(event) => update({ method: event.target.value.toUpperCase() })}
              />
              <datalist id={methodListId}>
                {METHODS.map((method) => (
                  <option key={method} value={method} />
                ))}
              </datalist>
              <Input
                aria-label="URL"
                className="flex-1 font-mono"
                value={form.url}
                onChange={(event) => update({ url: event.target.value })}
              />
            </div>

            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <span className="text-sm font-medium">{t("Headers")}</span>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => update({ rows: [...form.rows, ...toRows([{ name: "", value: "" }])] })}
                >
                  <PlusIcon />
                  {t("Add header")}
                </Button>
              </div>
              <p className="text-xs text-muted-foreground">{t("Host is taken from the URL.")}</p>
              {form.dropped.length > 0 ? (
                <p className="text-xs text-muted-foreground">
                  {t("Not sent (hop-by-hop or recomputed by the server): {headers}", {
                    headers: form.dropped.join(", "),
                  })}
                </p>
              ) : null}
              {form.rows.map((row) => (
                <div key={row.key} className="flex items-center gap-2">
                  <Input
                    aria-label={t("Header name")}
                    className={cn(
                      "w-48 font-mono text-xs",
                      ignored.has(row.name.trim().toLowerCase()) && "line-through",
                    )}
                    placeholder={t("Name")}
                    value={row.name}
                    onChange={(event) => updateRow(row.key, { name: event.target.value })}
                  />
                  <Input
                    aria-label={t("Header value")}
                    className="flex-1 font-mono text-xs"
                    placeholder={t("Value")}
                    value={row.value}
                    onChange={(event) => updateRow(row.key, { value: event.target.value })}
                  />
                  <Button
                    size="icon"
                    variant="ghost"
                    aria-label={t("Remove header")}
                    onClick={() => update({ rows: form.rows.filter((candidate) => candidate.key !== row.key) })}
                  >
                    <XIcon />
                  </Button>
                </div>
              ))}
              {ignored.size > 0 ? (
                <p className="text-xs text-muted-foreground">
                  {t("Struck-through headers are not sent by the server.")}
                </p>
              ) : null}
            </div>

            <div className="space-y-2">
              <span className="text-sm font-medium">{t("Body")}</span>
              {form.binary ? (
                <WarningNote>
                  {t("The recorded body is binary (it contains NUL bytes). Replaying a binary body is not supported.")}
                </WarningNote>
              ) : (
                <>
                  <Textarea
                    aria-label={t("Body")}
                    className="min-h-40 font-mono text-xs"
                    value={form.body}
                    onChange={(event) => update({ body: event.target.value })}
                  />
                  {form.requestTooLarge ? (
                    <WarningNote>
                      {t("The request body is larger than {size} MiB and cannot be replayed.", {
                        size: REQUEST_BODY_LIMIT_MIB,
                      })}
                    </WarningNote>
                  ) : form.bodyPreviewOnly ? (
                    <WarningNote>
                      {t(
                        "The recorded body was too large to keep inline; only its preview is loaded, so replay is disabled for this exchange.",
                      )}
                    </WarningNote>
                  ) : null}
                </>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-4">
              <Button onClick={send} disabled={!canSend}>
                {sending ? <Loader2Icon className="animate-spin" /> : <SendIcon />}
                {t("Send")}
              </Button>
              <label htmlFor={applyRulesId} className="flex cursor-pointer items-center gap-2 text-xs select-none">
                <Checkbox
                  id={applyRulesId}
                  checked={form.applyRules}
                  onCheckedChange={(checked) => update({ applyRules: checked === true })}
                />
                <span>{t("Apply capture rewrite rules")}</span>
              </label>
            </div>

            {error ? (
              <div className="space-y-1 rounded-md border border-red-500/40 bg-red-500/10 p-3 text-xs">
                <div className="font-medium text-red-600 dark:text-red-400">{error.title}</div>
                <div className="break-all">{error.message}</div>
              </div>
            ) : null}
          </div>
        </Card>

        <Card className="min-w-0 p-4">
          <h2 className="mb-3 text-sm font-semibold">{t("Response")}</h2>
          <Tabs value={responseTab} onValueChange={setResponseTab}>
            <TabsList className="grid w-full grid-cols-3">
              <TabsTrigger value="original">{t("Original")}</TabsTrigger>
              <TabsTrigger value="replay">{t("Replay")}</TabsTrigger>
              <TabsTrigger value="compare">{t("Compare")}</TabsTrigger>
            </TabsList>
            <TabsContent value="original" className="mt-4 space-y-3">
              <div className="flex flex-wrap items-center gap-2 text-xs">
                <Badge
                  variant="secondary"
                  className={cn(
                    "font-mono tabular-nums",
                    baselineStatus > 0 ? httpStatusTone(baselineStatus) : "text-muted-foreground",
                  )}
                >
                  {baselineStatus > 0 ? baselineStatus : "—"}
                </Badge>
                {capturedAt ? <span className="text-muted-foreground">{capturedAt}</span> : null}
              </div>
              {source.binaryResponse ? (
                <WarningNote>{t("The baseline response body is binary; body comparison is unavailable.")}</WarningNote>
              ) : null}
              {source.responseTruncated ? (
                <WarningNote>
                  {t(
                    "The baseline response is larger than {size} MiB; the comparison uses only the first {size} MiB.",
                    {
                      size: 2,
                    },
                  )}
                </WarningNote>
              ) : null}
              {source.responsePreviewOnly ? (
                <WarningNote>
                  {t("The baseline response is only a preview; the comparison may not cover the full response.")}
                </WarningNote>
              ) : null}
              <div className="-mx-4">
                <HttpCodeBlock raw={source.baselineResponseRaw} />
              </div>
            </TabsContent>
            <TabsContent value="replay" className="mt-4">
              {sending ? (
                <div className="flex items-center gap-2 py-10 text-xs text-muted-foreground">
                  <Loader2Icon className="size-3.5 animate-spin" />
                  {t("Sending…")}
                </div>
              ) : result ? (
                <LatestReplayResult result={result} />
              ) : (
                <Hint>{t("Send the request to see the replayed response.")}</Hint>
              )}
            </TabsContent>
            <TabsContent value="compare" className="mt-4">
              {sending ? (
                <div className="flex items-center gap-2 py-10 text-xs text-muted-foreground">
                  <Loader2Icon className="size-3.5 animate-spin" />
                  {t("Sending…")}
                </div>
              ) : result ? (
                <ResponseCompare
                  baselineRaw={source.baselineResponseRaw}
                  replayRaw={result.raw}
                  baselineBinary={source.binaryResponse}
                  baselineTruncated={source.responseTruncated}
                  baselinePreviewOnly={source.responsePreviewOnly}
                  replayTruncated={result.truncated}
                />
              ) : (
                <Hint>{t("Send the request to compare responses.")}</Hint>
              )}
            </TabsContent>
          </Tabs>
        </Card>
      </div>
    </div>
  );
}
