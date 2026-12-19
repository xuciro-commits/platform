import { Skeleton } from "@astryxdesign/core/Skeleton";
import { lazy, Suspense, useMemo } from "react";
import { t } from "../../i18n";
import type { FlowEdge, FlowNode } from "../../pages/FlowCanvas";
import { recordList } from "../../pages/RecordList";
import { ProcessDiagnosticsPanel } from "../../pages/StudioUnifiedPages";

const FlowCanvas = lazy(() => import("../../pages/FlowCanvas"));

type RawStep = {
  name?: string;
  title?: string;
  kind?: string;
  act?: string;
  protocol?: string;
  next?: string;
  branches?: string[];
  cases?: Record<string, string>;
  body?: string;
  target?: { source?: string; value?: unknown; path?: string[] };
  notify?: { title?: string; role?: string; field?: string };
  message?: { channel?: string };
};

function ProcessFlowPanel({ values }: { values: Record<string, unknown> }) {
  const { nodes, edges } = useMemo(() => {
    const objectName = typeof values.object === "string" ? values.object : "";
    const whenState = typeof values.when === "string" ? values.when : "";
    const every = typeof values.every === "string" ? values.every : "";
    const hasTrigger = Boolean(values.trigger);
    const steps = Array.isArray(values.steps) ? (values.steps as RawStep[]) : [];

    const triggerTitle = every
      ? `${t("Schedule")} · ${every}`
      : objectName
        ? objectName
        : t("Manual start");
    const triggerSub = whenState
      ? `${t("When")}: ${whenState}`
      : hasTrigger
        ? t("Condition trigger")
        : undefined;

    const outNodes: FlowNode[] = [
      {
        id: "__trigger__",
        kind: t("Trigger"),
        title: triggerTitle,
        subtitle: triggerSub,
      },
    ];
    const outEdges: FlowEdge[] = [];

    for (const step of steps) {
      const id = String(step.name || "");
      if (!id) continue;
      let subtitle = step.act || step.protocol || "";
      if (step.target?.source === "literal" && typeof step.target.value === "string") {
        subtitle = subtitle ? `${subtitle} → ${step.target.value}` : step.target.value;
      } else if (step.notify?.title) {
        subtitle = step.notify.title;
      } else if (step.message?.channel) {
        subtitle = `#${step.message.channel}`;
      }
      outNodes.push({
        id,
        kind: t(step.kind || "step"),
        title: step.title || id,
        subtitle: subtitle || undefined,
      });
    }

    if (steps[0]?.name) {
      outEdges.push({ id: `e:__trigger__:${steps[0].name}`, from: "__trigger__", to: steps[0].name });
    }
    steps.forEach((step, idx) => {
      const from = String(step.name || "");
      if (!from) return;
      if (step.next) {
        outEdges.push({ id: `e:${from}:${step.next}`, from, to: step.next });
      } else if (
        !step.branches?.length &&
        !step.cases &&
        step.kind !== "end" &&
        step.kind !== "join" &&
        steps[idx + 1]?.name
      ) {
        outEdges.push({ id: `e:${from}:${steps[idx + 1].name}`, from, to: String(steps[idx + 1].name) });
      }
      for (const b of step.branches ?? []) {
        if (b) outEdges.push({ id: `e:${from}:branch:${b}`, from, to: b });
      }
      for (const [k, target] of Object.entries(step.cases ?? {})) {
        if (target) outEdges.push({ id: `e:${from}:case:${k}:${target}`, from, to: target });
      }
      if (step.body) {
        outEdges.push({ id: `e:${from}:body:${step.body}`, from, to: step.body });
      }
    });

    return { nodes: outNodes, edges: outEdges };
  }, [values]);

  return (
    <Suspense fallback={<Skeleton height={420} />}>
      <FlowCanvas label={t("Automations")} nodes={nodes} edges={edges} />
    </Suspense>
  );
}

export default recordList({
  type: "build.process",
  project: true,
  title: "Automations",
  about: "An automation is a process of typed capability blocks that the platform runs as a native flow.",
  panels: [
    {
      value: "diagnostics",
      label: "Diagnostics",
      render: ({ values }) => <ProcessDiagnosticsPanel values={values} />,
    },
    {
      value: "flow",
      label: "Flow",
      render: ({ values }) => <ProcessFlowPanel values={values} />,
    },
  ],
});
