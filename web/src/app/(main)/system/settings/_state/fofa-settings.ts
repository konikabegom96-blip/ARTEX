import type { Settings } from "@/lib/types";

export type FofaSource = "settings" | "environment" | "none";

export interface FofaSettingsFormState {
  emailSet: boolean;
  keySet: boolean;
  source: FofaSource;
  canSave: boolean;
  canTest: boolean;
  canClear: boolean;
  patch: { fofa_email?: string; fofa_api_key?: string };
}

// Derive the FOFA credential form state. Inputs are never prefilled from the
// API (the server never returns the values); an empty input keeps that saved
// half, while a non-empty one replaces it. Saving requires a complete pair.
export function fofaSettingsForm(
  settings: Settings | undefined,
  emailInput: string,
  keyInput: string,
): FofaSettingsFormState {
  const email = emailInput.trim();
  const key = keyInput.trim();
  const emailSet = Boolean(settings?.fofa_email_set);
  const keySet = Boolean(settings?.fofa_key_set);
  const source: FofaSource = settings?.fofa_source ?? "none";
  const emailAfter = email !== "" || emailSet;
  const keyAfter = key !== "" || keySet;
  const patch: { fofa_email?: string; fofa_api_key?: string } = {};
  if (email !== "") patch.fofa_email = email;
  if (key !== "") patch.fofa_api_key = key;
  const hasInput = email !== "" || key !== "";
  const pairComplete = emailAfter && keyAfter;
  return {
    emailSet,
    keySet,
    source,
    canSave: Boolean(settings) && hasInput && pairComplete,
    canTest: Boolean(settings) && (hasInput ? pairComplete : source !== "none"),
    canClear: Boolean(settings) && (emailSet || keySet),
    patch,
  };
}
