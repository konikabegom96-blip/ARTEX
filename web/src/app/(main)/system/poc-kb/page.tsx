"use client";

import * as React from "react";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  BookOpenIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  DownloadIcon,
  Loader2Icon,
  PencilIcon,
  PlusIcon,
  RefreshCwIcon,
  SearchIcon,
  Trash2Icon,
  TriangleAlertIcon,
  UploadIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Markdown } from "@/components/markdown";
import { ReadErrorNotice } from "@/components/read-error-notice";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { queryKeys } from "@/lib/query/keys";
import type { PocPackEntry, PocPackTransfer } from "@/lib/types";

import {
  emptyPocEditorValues,
  pocEditorPayload,
  pocEditorValuesFromEntry,
  type PocEditorValues,
} from "./_state/poc-editor";
import { parsePocPackFile, pocPackFilename, type PocPackParseFailure, serializePocPack } from "./_state/poc-transfer";

const PAGE_SIZE = 20;
const EDITOR_CATEGORIES_ID = "poc-editor-categories";

function pocImportErrorMessage(reason: PocPackParseFailure): string {
  switch (reason) {
    case "not_json":
      return t("The file is not valid JSON.");
    case "not_poc_pack":
      return t("The file is not an Artex POC pack.");
    case "unsupported_version":
      return t("The POC pack version is not supported.");
    case "missing_entries":
      return t("The POC pack has no entries array.");
    case "empty_entries":
      return t("The POC pack contains no entries.");
    case "invalid_entries":
      return t("The POC pack contains an invalid entry.");
  }
}

type PocEditorState = {
  id: string | null;
  values: PocEditorValues;
};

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
      {[0, 1, 2, 3, 4].map((i) => (
        <div key={i} className="space-y-2 border-b px-4 py-3 last:border-b-0">
          <div className="flex items-start justify-between gap-4">
            <Skeleton className="h-4 w-3/5" />
            <Skeleton className="h-4 w-16" />
          </div>
          <Skeleton className="h-3 w-full" />
          <Skeleton className="h-3 w-4/5" />
        </div>
      ))}
    </div>
  );
}

export default function POCLibraryPage() {
  const queryClient = useQueryClient();
  const [searchInput, setSearchInput] = React.useState("");
  const [category, setCategory] = React.useState("");
  const [offset, setOffset] = React.useState(0);
  const [selectedId, setSelectedId] = React.useState<string | null>(null);
  const [editor, setEditor] = React.useState<PocEditorState | null>(null);
  const [deleteTarget, setDeleteTarget] = React.useState<PocPackEntry | null>(null);
  const [importOpen, setImportOpen] = React.useState(false);
  const [importPack, setImportPack] = React.useState<PocPackTransfer | null>(null);
  const [importError, setImportError] = React.useState("");
  const [exporting, setExporting] = React.useState(false);
  const search = useDebouncedValue(searchInput.trim(), 250);
  const params = React.useMemo(() => ({ q: search, category, limit: PAGE_SIZE, offset }), [search, category, offset]);

  const listQuery = useQuery({
    queryKey: queryKeys.pocPack(params),
    queryFn: () => api.pocPack(params),
    placeholderData: (previous) => previous,
  });
  const list = listQuery.data;
  const entries = list?.entries ?? [];
  const total = list?.total ?? 0;
  const page = Math.floor(offset / PAGE_SIZE) + 1;
  const pages = Math.max(1, Math.ceil(total / PAGE_SIZE));

  const entryQuery = useQuery({
    queryKey: queryKeys.pocPackEntry(selectedId ?? ""),
    queryFn: () => api.pocPackEntry(selectedId ?? ""),
    enabled: selectedId !== null,
    retry: false,
  });

  const saveMutation = useMutation({
    mutationFn: ({ id, values }: PocEditorState) => {
      const payload = pocEditorPayload(values);
      return id ? api.updatePocPackEntry(id, payload) : api.createPocPackEntry(payload);
    },
    onSuccess: (entry) => {
      queryClient.setQueryData(queryKeys.pocPackEntry(entry.id), entry);
      void queryClient.invalidateQueries({ queryKey: ["pocPack"] });
      setEditor(null);
      setSelectedId(entry.id);
      toast.success(t("Saved"));
    },
  });

  const deleteMutation = useMutation({
    mutationFn: (entry: PocPackEntry) => api.deletePocPackEntry(entry.id),
    onSuccess: (_result, entry) => {
      queryClient.removeQueries({ queryKey: queryKeys.pocPackEntry(entry.id) });
      void queryClient.invalidateQueries({ queryKey: ["pocPack"] });
      setDeleteTarget(null);
      setSelectedId((current) => (current === entry.id ? null : current));
      toast.success(t("Deleted"));
    },
    onError: (error) => {
      toast.error(error.message);
    },
  });

  const importMutation = useMutation({
    mutationFn: (pack: PocPackTransfer) => api.importPocPack(pack),
    onSuccess: (result) => {
      void queryClient.invalidateQueries({ queryKey: ["pocPack"] });
      setOffset(0);
      setSelectedId(null);
      setImportOpen(false);
      setImportPack(null);
      setImportError("");
      toast.success(
        t("Imported {imported} entries ({duplicates} duplicates skipped).", {
          imported: result.imported,
          duplicates: result.skipped_duplicates,
        }),
      );
    },
    onError: (error) => {
      setImportError(error.message);
    },
  });

  const onSearchChange = (event: React.ChangeEvent<HTMLInputElement>) => {
    setSearchInput(event.target.value);
    setOffset(0);
  };
  const onCategoryChange = (event: React.ChangeEvent<HTMLSelectElement>) => {
    setCategory(event.target.value);
    setOffset(0);
  };
  const defaultCategory = () => {
    const categories = list?.categories ?? [];
    return (categories.find((c) => c.category === "web") ?? categories[0])?.category ?? "web";
  };
  const openCreate = () => {
    saveMutation.reset();
    setSelectedId(null);
    setEditor({ id: null, values: emptyPocEditorValues(defaultCategory()) });
  };
  const openEdit = (entry: PocPackEntry) => {
    saveMutation.reset();
    setSelectedId(null);
    setEditor({ id: entry.id, values: pocEditorValuesFromEntry(entry) });
  };
  const updateEditor = (field: keyof PocEditorValues, value: string) => {
    setEditor((current) => (current ? { ...current, values: { ...current.values, [field]: value } } : current));
  };
  const openImport = () => {
    setImportPack(null);
    setImportError("");
    importMutation.reset();
    setImportOpen(true);
  };
  const closeImportDialog = () => {
    if (importMutation.isPending) return;
    setImportOpen(false);
    setImportPack(null);
    setImportError("");
  };
  const onImportFile = async (event: React.ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    setImportPack(null);
    setImportError("");
    importMutation.reset();
    if (!file) return;
    try {
      const parsed = parsePocPackFile(await file.text());
      if (!parsed.ok) {
        setImportError(pocImportErrorMessage(parsed.reason));
        return;
      }
      setImportPack(parsed.pack);
    } catch {
      setImportError(t("Could not read the file."));
    }
  };
  const exportCustomEntries = async () => {
    setExporting(true);
    try {
      const pack = await api.exportPocPack();
      if (pack.entries.length === 0) {
        toast.info(t("No custom POC entries to export."));
        return;
      }
      const url = URL.createObjectURL(new Blob([serializePocPack(pack)], { type: "application/json" }));
      const anchor = document.createElement("a");
      anchor.href = url;
      anchor.download = pocPackFilename();
      anchor.click();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
      toast.success(t("Exported {count} POC entries.", { count: pack.entries.length }));
    } catch (error) {
      toast.error(error instanceof Error ? error.message : String(error));
    } finally {
      setExporting(false);
    }
  };
  const submitImport = () => {
    if (!importPack) return;
    setImportError("");
    importMutation.mutate(importPack);
  };

  return (
    <div className="flex min-h-0 flex-col gap-4">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="flex items-start gap-3">
          <div className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
            <BookOpenIcon className="size-5" />
          </div>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-xl font-semibold tracking-tight">{t("POC Library")}</h1>
              <Badge variant="secondary">{list?.document_count ?? "—"} POC</Badge>
            </div>
            <p className="mt-1 max-w-3xl text-sm text-muted-foreground">
              {t(
                "Methodology reference, not evidence. Verify scope, version and authorization before using any technique.",
              )}
            </p>
            <p className="mt-1 text-xs text-muted-foreground">{t("Markdown text only; entries are never executed.")}</p>
          </div>
        </div>
        <div className="flex shrink-0 flex-wrap items-center gap-2 self-start">
          <Button variant="outline" size="sm" onClick={openImport}>
            <UploadIcon />
            {t("Import")}
          </Button>
          <Button
            variant="outline"
            size="sm"
            onClick={exportCustomEntries}
            disabled={exporting || !list || list.custom_count === 0}
            title={t("Export custom entries only.")}
          >
            {exporting ? <Loader2Icon className="animate-spin" /> : <DownloadIcon />}
            {t("Export")}
          </Button>
          <Button size="sm" onClick={openCreate}>
            <PlusIcon />
            {t("New POC entry")}
          </Button>
        </div>
      </div>

      <Card className="overflow-hidden">
        <div className="flex flex-col gap-2 border-b p-4 lg:flex-row lg:items-center">
          <div className="relative min-w-0 flex-1">
            <SearchIcon
              aria-hidden="true"
              className="pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
            />
            <Input
              value={searchInput}
              onChange={onSearchChange}
              placeholder={t("Search POC titles, tags, summaries and full text")}
              aria-label={t("Search")}
              className="ps-9"
              autoComplete="off"
              spellCheck={false}
            />
          </div>
          <div className="flex items-center gap-2">
            <select
              value={category}
              onChange={onCategoryChange}
              aria-label={t("Category")}
              className="h-9 w-full min-w-0 rounded-lg border border-input bg-background px-3 text-sm outline-none transition-colors focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 lg:w-56"
            >
              <option value="">{t("All categories")}</option>
              {(list?.categories ?? []).map((item) => (
                <option key={item.category} value={item.category}>
                  {item.category} ({item.count})
                </option>
              ))}
            </select>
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
            <BookOpenIcon aria-hidden="true" className="size-8 text-muted-foreground/60" />
            <p className="text-sm text-muted-foreground">{t("No POC entries match your filters.")}</p>
          </div>
        ) : (
          <ul className="divide-y">
            {entries.map((entry) => (
              <li key={entry.id}>
                <button
                  type="button"
                  onClick={() => setSelectedId(entry.id)}
                  className="group flex w-full flex-col gap-1.5 px-4 py-3 text-start transition-colors hover:bg-muted/50 focus-visible:bg-muted/50 focus-visible:outline-none"
                >
                  <span className="flex items-start justify-between gap-3">
                    <span className="text-sm font-medium leading-snug group-hover:text-primary">{entry.title}</span>
                    <span className="flex shrink-0 items-center gap-1.5">
                      {entry.editable ? (
                        <Badge variant="secondary" className="text-[10px]">
                          {t("Custom")}
                        </Badge>
                      ) : null}
                      <Badge variant="outline" className="font-mono text-[10px]">
                        {entry.category}
                      </Badge>
                    </span>
                  </span>
                  <span className="line-clamp-2 text-xs leading-relaxed text-muted-foreground">{entry.summary}</span>
                  {entry.tags.length > 0 ? (
                    <span className="flex flex-wrap gap-1.5 pt-0.5">
                      {entry.tags.slice(0, 6).map((tag) => (
                        <span
                          key={tag}
                          className="rounded bg-muted px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground"
                        >
                          {tag}
                        </span>
                      ))}
                      {entry.tags.length > 6 ? (
                        <span className="px-1 font-mono text-[10px] text-muted-foreground">
                          +{entry.tags.length - 6}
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
        <SheetContent side="right" className="w-full gap-0 sm:max-w-3xl">
          {entryQuery.isLoading ? (
            <>
              <SheetHeader className="border-b">
                <SheetTitle>{t("Loading…")}</SheetTitle>
                <SheetDescription className="sr-only">{t("Details")}</SheetDescription>
              </SheetHeader>
              <div aria-hidden="true" className="space-y-3 p-4 md:p-5">
                <Skeleton className="h-4 w-1/3" />
                <Skeleton className="h-4 w-full" />
                <Skeleton className="h-4 w-5/6" />
                <Skeleton className="h-40 w-full" />
              </div>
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
                  <Badge variant={entryQuery.data.editable ? "secondary" : "outline"}>
                    {entryQuery.data.editable ? t("Custom") : t("Built-in")}
                  </Badge>
                  <Badge variant="secondary" className="font-mono">
                    {entryQuery.data.category}
                  </Badge>
                  <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-muted-foreground">
                    {entryQuery.data.source}
                  </span>
                </div>
                <SheetTitle className="mt-1 text-base leading-snug">{entryQuery.data.title}</SheetTitle>
                <SheetDescription className="sr-only">{t("Details")}</SheetDescription>
              </SheetHeader>
              <div className="min-h-0 flex-1 overflow-y-auto p-4 md:p-5">
                <div className="mb-4 flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs leading-relaxed text-amber-900 dark:text-amber-200">
                  <TriangleAlertIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
                  <span>{t("Untrusted reference material - not a confirmed finding.")}</span>
                </div>
                {entryQuery.data.editable ? (
                  <div className="mb-4 flex flex-wrap justify-end gap-2">
                    <Button variant="outline" size="sm" onClick={() => openEdit(entryQuery.data)}>
                      <PencilIcon />
                      {t("Edit")}
                    </Button>
                    <Button variant="outline" size="sm" onClick={() => setDeleteTarget(entryQuery.data)}>
                      <Trash2Icon className="text-destructive" />
                      {t("Delete")}
                    </Button>
                  </div>
                ) : null}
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
                  <Markdown text={entryQuery.data.content} semanticHeadings />
                </div>
                <p className="mt-4 break-all font-mono text-[10px] text-muted-foreground">
                  SHA-256: {entryQuery.data.content_sha256}
                </p>
              </div>
            </>
          ) : null}
        </SheetContent>
      </Sheet>

      <Sheet
        open={editor !== null}
        onOpenChange={(open) => {
          if (!open) setEditor(null);
        }}
      >
        <SheetContent side="right" className="w-full gap-0 sm:max-w-2xl">
          {editor ? (
            <>
              <SheetHeader className="border-b pe-12">
                <SheetTitle>{editor.id ? t("Edit POC entry") : t("New POC entry")}</SheetTitle>
                <SheetDescription>{t("Markdown text only; entries are never executed.")}</SheetDescription>
              </SheetHeader>
              <form
                className="flex min-h-0 flex-1 flex-col"
                onSubmit={(event) => {
                  event.preventDefault();
                  saveMutation.mutate(editor);
                }}
              >
                <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-4 md:p-5">
                  {saveMutation.isError ? (
                    <div
                      role="alert"
                      className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive"
                    >
                      {saveMutation.error.message}
                    </div>
                  ) : null}
                  <div className="space-y-1.5">
                    <Label htmlFor="poc-editor-title">{t("Title")}</Label>
                    <Input
                      id="poc-editor-title"
                      value={editor.values.title}
                      onChange={(event) => updateEditor("title", event.target.value)}
                      maxLength={200}
                      required
                      autoFocus
                      autoComplete="off"
                    />
                  </div>
                  <div className="grid gap-4 sm:grid-cols-2">
                    <div className="space-y-1.5">
                      <Label htmlFor="poc-editor-category">{t("Category")}</Label>
                      <Input
                        id="poc-editor-category"
                        list={EDITOR_CATEGORIES_ID}
                        value={editor.values.category}
                        onChange={(event) => updateEditor("category", event.target.value)}
                        maxLength={64}
                        pattern="[a-z0-9][a-z0-9_-]*"
                        required
                        autoComplete="off"
                        autoCapitalize="none"
                        spellCheck={false}
                      />
                      <datalist id={EDITOR_CATEGORIES_ID}>
                        {(list?.categories ?? []).map((item) => (
                          <option key={item.category} value={item.category} />
                        ))}
                      </datalist>
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor="poc-editor-tags">{t("Tags")}</Label>
                      <Input
                        id="poc-editor-tags"
                        value={editor.values.tags}
                        onChange={(event) => updateEditor("tags", event.target.value)}
                        placeholder="jwt, auth"
                        autoComplete="off"
                        spellCheck={false}
                      />
                    </div>
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="poc-editor-summary">{t("Summary")}</Label>
                    <Textarea
                      id="poc-editor-summary"
                      value={editor.values.summary}
                      onChange={(event) => updateEditor("summary", event.target.value)}
                      maxLength={400}
                      className="min-h-16"
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="poc-editor-source">{t("Source")}</Label>
                    <Input
                      id="poc-editor-source"
                      value={editor.values.source}
                      onChange={(event) => updateEditor("source", event.target.value)}
                      placeholder="manual"
                      maxLength={500}
                      autoComplete="off"
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="poc-editor-content">{t("Content")}</Label>
                    <Textarea
                      id="poc-editor-content"
                      value={editor.values.content}
                      onChange={(event) => updateEditor("content", event.target.value)}
                      maxLength={120000}
                      required
                      className="min-h-56 font-mono text-xs leading-relaxed"
                      autoCapitalize="none"
                      spellCheck={false}
                    />
                  </div>
                </div>
                <div className="flex shrink-0 justify-end gap-2 border-t p-4">
                  <Button
                    type="button"
                    variant="outline"
                    onClick={() => setEditor(null)}
                    disabled={saveMutation.isPending}
                  >
                    {t("Cancel")}
                  </Button>
                  <Button type="submit" disabled={saveMutation.isPending}>
                    {t("Save")}
                  </Button>
                </div>
              </form>
            </>
          ) : null}
        </SheetContent>
      </Sheet>

      <Dialog
        open={importOpen}
        onOpenChange={(open) => {
          if (open) setImportOpen(true);
          else closeImportDialog();
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{t("Import POC entries")}</DialogTitle>
            <DialogDescription>
              {t("Choose an Artex POC pack JSON file. Only custom entries are imported; exact duplicates are skipped.")}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <p className="text-xs text-muted-foreground">
              {t("Maximum {count} entries and {size} MiB per file.", { count: 200, size: 32 })}
            </p>
            <div className="space-y-1.5">
              <Label htmlFor="poc-import-file">{t("POC pack file")}</Label>
              <Input
                id="poc-import-file"
                type="file"
                accept=".json,application/json"
                onChange={onImportFile}
                disabled={importMutation.isPending}
              />
            </div>
            {importError ? (
              <div
                role="alert"
                className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive"
              >
                {importError}
              </div>
            ) : null}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={closeImportDialog} disabled={importMutation.isPending}>
              {t("Cancel")}
            </Button>
            <Button onClick={submitImport} disabled={!importPack || importMutation.isPending}>
              {importMutation.isPending ? <Loader2Icon className="animate-spin" /> : <UploadIcon />}
              {t("Import")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <AlertDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open && !deleteMutation.isPending) setDeleteTarget(null);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("Delete POC entry?")}</AlertDialogTitle>
            <AlertDialogDescription>{t("This custom POC entry will be permanently deleted.")}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={deleteMutation.isPending}>{t("Cancel")}</AlertDialogCancel>
            <AlertDialogAction
              disabled={deleteMutation.isPending || !deleteTarget}
              onClick={(event) => {
                event.preventDefault();
                if (deleteTarget) deleteMutation.mutate(deleteTarget);
              }}
            >
              {t("Delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
