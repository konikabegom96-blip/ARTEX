"use client";

import Link from "next/link";
import { BookOpenCheckIcon, BrainCircuitIcon, RocketIcon, ShieldAlertIcon, TargetIcon } from "lucide-react";
import { GuideSteps } from "@/app/(main)/_components/guide-steps";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { t } from "@/i18n";

export default function GuidePage() {
  return (
    <div className="flex min-h-0 flex-col gap-4">
      <div className="flex items-start gap-3">
        <div className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
          <BookOpenCheckIcon className="size-5" />
        </div>
        <div className="min-w-0">
          <h1 className="text-xl font-semibold tracking-tight">{t("Guide")}</h1>
          <p className="mt-1 max-w-3xl text-sm text-muted-foreground">
            {t("Follow these steps to complete an authorized task safely.")}
          </p>
        </div>
      </div>

      <Card className="p-4">
        <h2 className="text-sm font-semibold">{t("Getting started")}</h2>
        <div className="mt-3">
          <GuideSteps />
        </div>
      </Card>

      <div className="flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs leading-relaxed text-amber-900 dark:text-amber-200">
        <ShieldAlertIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
        <span>
          {t("Do not disable authentication, scope checks, target gates or the sandbox to make a task start.")}
        </span>
      </div>

      <Card className="flex flex-wrap items-center gap-2 p-4">
        <Button asChild variant="outline">
          <Link href="/quick-start">
            <RocketIcon />
            {t("Quick Start")}
          </Link>
        </Button>
        <Button asChild variant="outline">
          <Link href="/system/llm">
            <BrainCircuitIcon />
            {t("Configure LLM")}
          </Link>
        </Button>
        <Button asChild variant="outline">
          <Link href="/function/tasks">
            <TargetIcon />
            {t("Tasks")}
          </Link>
        </Button>
      </Card>
    </div>
  );
}
