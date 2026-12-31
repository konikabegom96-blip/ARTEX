"use client";

import * as React from "react";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRoundIcon } from "lucide-react";
import { toast } from "sonner";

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
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { writeQueryData } from "@/lib/query/client";
import { queryKeys } from "@/lib/query/keys";
import type { Settings } from "@/lib/types";

import { fofaSettingsForm, type FofaSource } from "./_state/fofa-settings";

function sourceLabel(source: FofaSource): string {
  if (source === "settings") return t("Using saved credentials");
  if (source === "environment") return t("Using environment credentials (FOFA_EMAIL / FOFA_KEY)");
  return t("Not configured");
}

export function FofaSettingsCard() {
  const queryClient = useQueryClient();
  const [emailInput, setEmailInput] = React.useState("");
  const [keyInput, setKeyInput] = React.useState("");
  const [error, setError] = React.useState("");
  const [confirmClear, setConfirmClear] = React.useState(false);
  const [testSucceeded, setTestSucceeded] = React.useState(false);

  const settingsQuery = useQuery({ queryKey: queryKeys.settings(), queryFn: api.settings });
  const settings = settingsQuery.data;
  const form = fofaSettingsForm(settings, emailInput, keyInput);
  const loaded = Boolean(settings);
  const incompletePair =
    loaded && (emailInput.trim() !== "" || form.emailSet) !== (keyInput.trim() !== "" || form.keySet);

  const applySaved = (saved: Settings) => {
    void writeQueryData<Settings>(queryClient, queryKeys.settings(), (old) => {
      if (!old) return saved;
      return {
        ...old,
        fofa_email_set: saved.fofa_email_set,
        fofa_key_set: saved.fofa_key_set,
        fofa_source: saved.fofa_source,
      };
    });
    setEmailInput("");
    setKeyInput("");
    setError("");
    setTestSucceeded(false);
  };

  const saveMutation = useMutation({
    mutationFn: (patch: Partial<Settings>) => api.setSettings(patch),
    onSuccess: (saved) => {
      applySaved(saved);
      toast.success(t("Saved"));
    },
    onError: (cause) => setError(cause.message),
  });

  const clearMutation = useMutation({
    mutationFn: () => api.setSettings({ fofa_email: "", fofa_api_key: "" }),
    onSuccess: (saved) => {
      applySaved(saved);
      setConfirmClear(false);
      toast.success(t("FOFA credentials cleared."));
    },
    onError: (cause) => {
      setConfirmClear(false);
      setError(cause.message);
    },
  });

  const testMutation = useMutation({
    mutationFn: () => api.testFofa(form.patch),
    onSuccess: (result) => {
      if (result.ok) {
        setError("");
        setTestSucceeded(true);
        return;
      }
      setTestSucceeded(false);
      setError(result.error ?? t("FOFA credentials could not be verified."));
    },
    onError: (cause) => {
      setTestSucceeded(false);
      setError(cause.message);
    },
  });

  const pending = saveMutation.isPending || clearMutation.isPending || testMutation.isPending;
  const save = () => {
    if (!form.canSave) return;
    setError("");
    setTestSucceeded(false);
    saveMutation.mutate(form.patch);
  };
  const test = () => {
    if (!form.canTest) return;
    setError("");
    setTestSucceeded(false);
    testMutation.mutate();
  };

  return (
    <Card className="mb-4 break-inside-avoid md:mb-6">
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <KeyRoundIcon className="size-4" />
          {t("FOFA credentials")}
        </CardTitle>
        <CardDescription>
          {t(
            "Credentials for the built-in fofa_account and fofa_search tools. They are encrypted at rest and never returned by the API; saved values take precedence over the environment.",
          )}
          <br />
          {t(
            "Clearing saved credentials falls back to FOFA_EMAIL and FOFA_KEY; the optional FOFA MCP preset still reads its own environment variables.",
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <span className="text-muted-foreground">{t("Status")}</span>
          <span className="font-medium">{loaded ? sourceLabel(form.source) : t("Loading…")}</span>
        </div>

        {error ? (
          <div
            role="alert"
            className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive"
          >
            {error}
          </div>
        ) : null}

        {testSucceeded ? (
          <div
            role="status"
            className="rounded-md border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-700 dark:text-emerald-400"
          >
            {t("FOFA credentials are valid.")}
          </div>
        ) : null}

        <div className="flex flex-col gap-2">
          <Label htmlFor="fofa-email" className="text-sm font-normal text-muted-foreground">
            {t("FOFA email")}
          </Label>
          <Input
            id="fofa-email"
            type="email"
            inputMode="email"
            autoComplete="off"
            spellCheck={false}
            placeholder={form.emailSet ? t("Configured (leave empty to keep)") : t("Enter FOFA email")}
            value={emailInput}
            disabled={!loaded || pending}
            onChange={(event) => {
              setEmailInput(event.target.value);
              setError("");
              setTestSucceeded(false);
            }}
          />
        </div>

        <div className="flex flex-col gap-2">
          <Label htmlFor="fofa-api-key" className="text-sm font-normal text-muted-foreground">
            {t("FOFA API key")}
          </Label>
          <Input
            id="fofa-api-key"
            type="password"
            autoComplete="new-password"
            placeholder={form.keySet ? t("Configured (leave empty to keep)") : t("Enter FOFA API key")}
            value={keyInput}
            disabled={!loaded || pending}
            onChange={(event) => {
              setKeyInput(event.target.value);
              setError("");
              setTestSucceeded(false);
            }}
          />
        </div>

        {incompletePair ? (
          <p className="text-xs text-amber-500">{t("FOFA email and API key must be saved together.")}</p>
        ) : null}

        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" onClick={save} disabled={!loaded || pending || !form.canSave}>
            {t("Save")}
          </Button>
          <Button type="button" variant="outline" onClick={test} disabled={!loaded || pending || !form.canTest}>
            {testMutation.isPending ? t("Testing…") : t("Test credentials")}
          </Button>
          <Button
            type="button"
            variant="outline"
            onClick={() => setConfirmClear(true)}
            disabled={!loaded || pending || !form.canClear}
          >
            {t("Clear saved credentials")}
          </Button>
        </div>
        <p className="text-muted-foreground text-xs">
          {t("Enter new values to test them before saving, or leave both fields empty to test the active credentials.")}
        </p>
      </CardContent>

      <AlertDialog
        open={confirmClear}
        onOpenChange={(open) => {
          if (!clearMutation.isPending) setConfirmClear(open);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("Clear saved FOFA credentials?")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                "The saved email and API key will be removed. If FOFA_EMAIL and FOFA_KEY are set in the panel environment, the tools will use those instead.",
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={clearMutation.isPending}>{t("Cancel")}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={clearMutation.isPending}
              onClick={(event) => {
                event.preventDefault();
                setError("");
                setTestSucceeded(false);
                clearMutation.mutate();
              }}
            >
              {t("Clear credentials")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  );
}
