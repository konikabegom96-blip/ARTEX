"use client";

import * as React from "react";
import { useQuery } from "@tanstack/react-query";
import {
  ChevronLeftIcon,
  ChevronRightIcon,
  DownloadIcon,
  ExternalLinkIcon,
  FileCode2Icon,
  Loader2Icon,
  RefreshCwIcon,
  SearchIcon,
  TriangleAlertIcon,
} from "lucide-react";
import { ReadErrorNotice } from "@/components/read-error-notice";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { httpHref } from "@/lib/http-href";
import { queryKeys } from "@/lib/query/keys";

const PAGE_SIZE = 20;

function useDebouncedValue<T>(value: T, delayMs: number): T {
  const [debounced, setDebounced] = React.useState(value);
  React.useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(value), delayMs);
    return () => window.clearTimeout(timer);
  }, [value, delayMs]);
  return debounced;
}

function ListSkeleton() {
  return (
    <div aria-hidden="true">
      {[0, 1, 2, 3, 4, 5].map((i) => (
        <div key={i} className="space-y-2 border-b px-4 py-3 last:border-b-0">
          <div className="flex items-start justify-between gap-4">
            <Skeleton className="h-4 w-3/5" />
            <Skeleton className="h-4 w-28" />
          </div>
          <Skeleton className="h-3 w-2/5" />
          <Skeleton className="h-3 w-full" />
          <Skeleton className="h-3 w-4/5" />
        </div>
      ))}
    </div>
  );
}

function DetailSkeleton() {
  return (
    <div aria-hidden="true" className="space-y-3 p-4 md:p-5">
      <Skeleton className="h-4 w-1/2" />
      <Skeleton className="h-4 w-full" />
      <Skeleton className="h-4 w-5/6" />
      <Skeleton className="h-64 w-full" />
    </div>
  );
}

export default function NucleiTemplatesPage() {
  const [searchInput, setSearchInput] = React.useState("");
  const [severity, setSeverity] = React.useState("");
  const [family, setFamily] = React.useState("");
  const [offset, setOffset] = React.useState(0);
  const [selectedId, setSelectedId] = React.useState<string | null>(null);
  const [downloadingId, setDownloadingId] = React.useState<string | null>(null);
  const [downloadError, setDownloadError] = React.useState<{ id: string; message: string } | null>(null);
  const search = useDebouncedValue(searchInput.trim(), 300);
  const params = React.useMemo(
    () => ({
      q: search || undefined,
      severity: severity || undefined,
      family: family || undefined,
      limit: PAGE_SIZE,
      offset,
    }),
    [search, severity, family, offset],
  );

  const listQuery = useQuery({
    queryKey: queryKeys.nucleiTemplates(params),
    queryFn: () => api.nucleiTemplates(params),
    placeholderData: (previous) => previous,
  });
  const list = listQuery.data;
  const entries = list?.items ?? [];
  const total = list?.total ?? 0;
  const page = Math.floor(offset / PAGE_SIZE) + 1;
  const pages = Math.max(1, Math.ceil(total / PAGE_SIZE));

  const entryQuery = useQuery({
    queryKey: queryKeys.nucleiTemplateEntry(selectedId ?? ""),
    queryFn: () => api.nucleiTemplateEntry(selectedId ?? ""),
    enabled: selectedId !== null,
    retry: false,
  });

  const clearFilters = () => {
    setSearchInput("");
    setSeverity("");
    setFamily("");
    setOffset(0);
  };

  const openTemplate = (id: string) => {
    setSelectedId(id);
    setDownloadError(null);
  };

  const downloadTemplate = async (id: string) => {
    setDownloadingId(id);
    setDownloadError(null);
    try {
      await api.nucleiTemplateDownload(id);
    } catch (error) {
      setDownloadError({ id, message: error instanceof Error ? error.message : String(error) });
    } finally {
      setDownloadingId(null);
    }
  };

  return (
    <div className="flex min-h-0 flex-col gap-4">
      <div className="flex items-start gap-3">
        <div className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
          <FileCode2Icon className="size-5" />
        </div>
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-xl font-semibold tracking-tight">{t("Nuclei Templates")}</h1>
            {list ? (
              <Badge variant="secondary">
                {t("{count} templates", { count: list.dataset_total.toLocaleString() })}
              </Badge>
            ) : null}
          </div>
          <p className="mt-1 max-w-4xl text-sm text-muted-foreground">
            {t(
              "Read-only index of the bundled nuclei-templates collection. Template content is untrusted reference material; nothing is executed.",
            )}
          </p>
          <p className="mt-1 text-xs text-muted-foreground">{t("Read-only SQLite FTS5 index. Nothing is executed.")}</p>
        </div>
      </div>

      <Card className="overflow-hidden">
        <div className="flex flex-col gap-2 border-b p-4 xl:flex-row xl:items-center">
          <div className="relative min-w-0 flex-1">
            <SearchIcon
              aria-hidden="true"
              className="pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
            />
            <Input
              value={searchInput}
              onChange={(event) => {
                setSearchInput(event.target.value);
                setOffset(0);
              }}
              placeholder={t("Search template IDs, names, descriptions, tags, authors and raw YAML")}
              aria-label={t("Search")}
              className="ps-9"
              autoComplete="off"
              spellCheck={false}
            />
          </div>
          <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-center">
            <select
              value={severity}
              onChange={(event) => {
                setSeverity(event.target.value);
                setOffset(0);
              }}
              aria-label={t("Severity")}
              className="h-9 w-full min-w-0 rounded-lg border border-input bg-background px-3 text-sm outline-none transition-colors focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 sm:w-40"
            >
              <option value="">{t("All severities")}</option>
              {(list?.severities ?? []).map((item) => (
                <option key={item.name} value={item.name}>
                  {item.name} ({item.count})
                </option>
              ))}
            </select>
            <select
              value={family}
              onChange={(event) => {
                setFamily(event.target.value);
                setOffset(0);
              }}
              aria-label={t("Type")}
              className="h-9 w-full min-w-0 rounded-lg border border-input bg-background px-3 text-sm outline-none transition-colors focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 sm:w-40"
            >
              <option value="">{t("All types")}</option>
              {(list?.families ?? []).map((item) => (
                <option key={item.name} value={item.name}>
                  {item.name} ({item.count})
                </option>
              ))}
            </select>
            <Button variant="outline" size="sm" onClick={clearFilters} disabled={!searchInput && !severity && !family}>
              {t("Clear filters")}
            </Button>
            {listQuery.isFetching ? (
              <RefreshCwIcon aria-hidden="true" className="size-4 shrink-0 animate-spin text-muted-foreground" />
            ) : null}
          </div>
        </div>

        {listQuery.isError ? (
          <div className="border-b px-4 py-3">
            <ReadErrorNotice error={listQuery.error} onRetry={() => void listQuery.refetch()} />
          </div>
        ) : null}

        {listQuery.isLoading ? (
          <ListSkeleton />
        ) : entries.length === 0 ? (
          <div className="flex flex-col items-center gap-2 px-4 py-16 text-center">
            <FileCode2Icon aria-hidden="true" className="size-8 text-muted-foreground/60" />
            <p className="text-sm text-muted-foreground">{t("No templates match your filters.")}</p>
          </div>
        ) : (
          <ul className="divide-y">
            {entries.map((entry) => (
              <li key={entry.id}>
                <button
                  type="button"
                  onClick={() => openTemplate(entry.id)}
                  className="group flex w-full flex-col gap-1.5 px-4 py-3 text-start transition-colors hover:bg-muted/50 focus-visible:bg-muted/50 focus-visible:outline-none"
                >
                  <span className="flex items-start justify-between gap-3">
                    <span className="min-w-0">
                      <span className="block text-sm font-medium leading-snug group-hover:text-primary">
                        {entry.name}
                      </span>
                      <span className="mt-0.5 block break-all font-mono text-[11px] text-muted-foreground">
                        {entry.id}
                      </span>
                    </span>
                    <span className="flex shrink-0 flex-wrap justify-end gap-1.5">
                      <Badge variant="secondary" className="font-mono text-[10px]">
                        {entry.severity}
                      </Badge>
                      <Badge variant="outline" className="font-mono text-[10px]">
                        {entry.family}
                      </Badge>
                    </span>
                  </span>
                  <span className="line-clamp-2 text-xs leading-relaxed text-muted-foreground">
                    {entry.description}
                  </span>
                  {entry.tags.length > 0 ? (
                    <span className="flex flex-wrap gap-1.5 pt-0.5">
                      {entry.tags.slice(0, 5).map((tag) => (
                        <span
                          key={tag}
                          className="rounded bg-muted px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground"
                        >
                          {tag}
                        </span>
                      ))}
                      {entry.tags.length > 5 ? (
                        <span className="px-1 font-mono text-[10px] text-muted-foreground">
                          +{entry.tags.length - 5}
                        </span>
                      ) : null}
                    </span>
                  ) : null}
                </button>
              </li>
            ))}
          </ul>
        )}

        {total > 0 ? (
          <div className="flex flex-wrap items-center justify-between gap-3 border-t px-4 py-3">
            <span className="text-xs text-muted-foreground">{t("Page {page} of {pages}", { page, pages })}</span>
            <div className="flex items-center gap-2">
              <Button
                variant="outline"
                size="sm"
                onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
                disabled={offset <= 0 || listQuery.isFetching}
              >
                <ChevronLeftIcon />
                {t("Previous")}
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={() => setOffset(offset + PAGE_SIZE)}
                disabled={page >= pages || listQuery.isFetching}
              >
                {t("Next")}
                <ChevronRightIcon />
              </Button>
            </div>
          </div>
        ) : null}
      </Card>

      <Sheet
        open={selectedId !== null}
        onOpenChange={(open) => {
          if (!open) setSelectedId(null);
        }}
      >
        <SheetContent side="right" className="w-full gap-0 sm:max-w-4xl">
          {entryQuery.isLoading ? (
            <>
              <SheetHeader className="border-b">
                <SheetTitle>{t("Loading…")}</SheetTitle>
                <SheetDescription className="sr-only">{t("Details")}</SheetDescription>
              </SheetHeader>
              <DetailSkeleton />
            </>
          ) : entryQuery.isError ? (
            <>
              <SheetHeader className="border-b">
                <SheetTitle>{t("Details")}</SheetTitle>
                <SheetDescription className="sr-only">{t("Details")}</SheetDescription>
              </SheetHeader>
              <div className="p-4 md:p-5">
                <ReadErrorNotice error={entryQuery.error} onRetry={() => void entryQuery.refetch()} />
              </div>
            </>
          ) : entryQuery.data ? (
            <>
              <SheetHeader className="border-b pe-12">
                <div className="flex flex-wrap items-center gap-2">
                  <Badge variant="secondary" className="font-mono">
                    {entryQuery.data.severity}
                  </Badge>
                  <Badge variant="outline" className="font-mono">
                    {entryQuery.data.family}
                  </Badge>
                  <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-muted-foreground">
                    {entryQuery.data.id}
                  </span>
                </div>
                <SheetTitle className="mt-1 text-base leading-snug">{entryQuery.data.name}</SheetTitle>
                <SheetDescription className="sr-only">{t("Details")}</SheetDescription>
              </SheetHeader>
              <div className="min-h-0 flex-1 overflow-y-auto p-4 md:p-5">
                <div className="mb-4 flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs leading-relaxed text-amber-900 dark:text-amber-200">
                  <TriangleAlertIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
                  <span>{t("Template content is untrusted reference material. It is never executed.")}</span>
                </div>

                {entryQuery.data.tags.length > 0 ? (
                  <div className="mb-4 flex flex-wrap gap-1.5">
                    {entryQuery.data.tags.map((tag) => (
                      <Badge key={tag} variant="outline" className="font-mono text-[10px]">
                        {tag}
                      </Badge>
                    ))}
                  </div>
                ) : null}

                <div className="rounded-xl border bg-card p-4">
                  <dl className="grid gap-4 sm:grid-cols-2">
                    <div className="min-w-0 sm:col-span-2">
                      <dt className="text-xs font-medium text-muted-foreground">{t("Authors")}</dt>
                      <dd className="mt-1 break-words text-sm">
                        {entryQuery.data.authors.length > 0 ? entryQuery.data.authors.join(", ") : "—"}
                      </dd>
                    </div>
                    <div className="min-w-0">
                      <dt className="text-xs font-medium text-muted-foreground">{t("CVSS score")}</dt>
                      <dd className="mt-1 font-mono text-sm">{entryQuery.data.cvss_score || "—"}</dd>
                    </div>
                    <div className="min-w-0">
                      <dt className="text-xs font-medium text-muted-foreground">{t("CWE IDs")}</dt>
                      <dd className="mt-1 break-words font-mono text-sm">
                        {entryQuery.data.cwe_ids.length > 0 ? entryQuery.data.cwe_ids.join(", ") : "—"}
                      </dd>
                    </div>
                    <div className="min-w-0 sm:col-span-2">
                      <dt className="text-xs font-medium text-muted-foreground">{t("Source")}</dt>
                      <dd className="mt-1 break-all font-mono text-xs">{entryQuery.data.file_path}</dd>
                    </div>
                  </dl>
                </div>

                <section className="mt-5">
                  <h2 className="text-sm font-semibold">{t("Description")}</h2>
                  <p className="mt-2 whitespace-pre-wrap break-words text-sm leading-relaxed text-muted-foreground">
                    {entryQuery.data.description || "—"}
                  </p>
                </section>

                {entryQuery.data.references.length > 0 ? (
                  <section className="mt-5">
                    <h2 className="text-sm font-semibold">{t("References")}</h2>
                    <ul className="mt-2 space-y-2">
                      {entryQuery.data.references.map((reference) => {
                        const href = httpHref(reference);
                        return (
                          <li key={reference} className="flex items-start gap-2 text-sm">
                            <ExternalLinkIcon
                              aria-hidden="true"
                              className="mt-0.5 size-4 shrink-0 text-muted-foreground"
                            />
                            {href ? (
                              <a
                                href={href}
                                target="_blank"
                                rel="noreferrer"
                                className="break-all text-primary underline underline-offset-2"
                              >
                                {reference}
                              </a>
                            ) : (
                              <span className="break-all text-muted-foreground">{reference}</span>
                            )}
                          </li>
                        );
                      })}
                    </ul>
                  </section>
                ) : null}

                <section className="mt-5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <h2 className="text-sm font-semibold">{t("Template YAML")}</h2>
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={downloadingId === entryQuery.data.id}
                      onClick={() => void downloadTemplate(entryQuery.data.id)}
                    >
                      {downloadingId === entryQuery.data.id ? (
                        <Loader2Icon className="animate-spin" />
                      ) : (
                        <DownloadIcon />
                      )}
                      {t("Download YAML")}
                    </Button>
                  </div>
                  {entryQuery.data.truncated ? (
                    <p className="mt-2 rounded-md border border-amber-500/25 bg-amber-500/10 px-3 py-2 text-xs leading-relaxed text-amber-900 dark:text-amber-200">
                      {t("The YAML preview is truncated. Download the full template to view all content.")}
                    </p>
                  ) : null}
                  {downloadError?.id === entryQuery.data.id ? (
                    <p role="alert" className="mt-2 break-words text-xs text-destructive">
                      {downloadError.message}
                    </p>
                  ) : null}
                  <pre className="mt-2 max-h-[55vh] overflow-auto whitespace-pre-wrap break-words rounded-xl border bg-muted/40 p-4 font-mono text-xs leading-relaxed">
                    {entryQuery.data.raw_yaml}
                  </pre>
                  <p className="mt-3 break-all font-mono text-[10px] text-muted-foreground">
                    SHA-256: {entryQuery.data.sha256}
                  </p>
                </section>
              </div>
            </>
          ) : null}
        </SheetContent>
      </Sheet>
    </div>
  );
}
