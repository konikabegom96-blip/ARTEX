import { t } from "@/i18n";

const steps = [
  t(
    "Authorization and scope: list only targets you are allowed to test and configure the target gate and operation constraints in the task form.",
  ),
  t(
    "Model: add or select a working LLM profile, or configure an environment provider, and use it in the task's LLM profile chain.",
  ),
  t(
    "Sandbox: provide a healthy artex-runner. ARTEX_SANDBOX=required refuses tasks until the runner and Docker are ready.",
  ),
  t(
    "Task: apply the generic authorized-testing template, replace every placeholder, and review asset intercept rules before starting.",
  ),
  t(
    "Review: watch approvals, task progress, findings, traffic and evidence. Stop immediately if a target is outside the approved scope.",
  ),
  t(
    "Report: verify findings, attach evidence, export the report, and archive the task when the engagement is complete.",
  ),
];

export function GuideSteps() {
  return (
    <ol className="list-decimal space-y-3 ps-5 text-sm leading-relaxed text-muted-foreground marker:font-semibold marker:text-foreground">
      {steps.map((step) => (
        <li key={step} className="ps-1">
          {step}
        </li>
      ))}
    </ol>
  );
}
