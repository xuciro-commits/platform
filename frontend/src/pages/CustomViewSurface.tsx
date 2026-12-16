import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Layout, LayoutContent, LayoutHeader, Stack, VStack } from "@astryxdesign/core/Layout";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  type Api,
  type CustomViewActRequest,
  type CustomViewSandboxHandle,
  type CustomViewSurface as SurfaceKind,
  HostRefusal,
  mountCustomViewSandbox,
  reasonOf,
  request,
  reread,
  send,
  useCustomViews,
  useObservations,
  useRead,
} from "../host";
import { t, useLocale } from "../i18n";
import { useRecordHref } from "../recordRoutes";
import { navigate } from "../router";
import { useIsDark } from "../shell/appearance";
import { isDangerAction, useAct } from "./act";
import { type Described, describe } from "./describe";
import { enterable } from "./fieldRules";
import { PageTitle, useGutter } from "./frame";
import { plain } from "./values";

const styles = stylex.create({
  root: { flexGrow: 1, minHeight: 0 },
  stageWrap: {
    position: "relative",
    width: "100%",
    flexGrow: 1,
    overflow: "hidden",
    borderRadius: radiusVars["--radius-container"],
    borderWidth: 1,
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-surface"],
  },
  stageFull: { minHeight: 540 },
  stageRecord: { minHeight: 440 },
  skeletonOverlay: {
    position: "absolute",
    inset: 0,
    zIndex: 1,
    padding: 16,
    backgroundColor: colorVars["--color-background-surface"],
  },
  frameHost: {
    flexGrow: 1,
    minHeight: "100%",
  },
});

export type CustomViewSurfaceProps = {
  descriptor: Api.CustomViewDescriptor;
  surface: SurfaceKind;
  described?: Described;
  actions: Api.Action[];
  observations?: Api.ObservationInfo[];
  recordId?: string;
  activeId?: string | null;
  records?: Record<string, unknown>[];
  record?: Record<string, unknown>;
  onSelect?: (id: string) => void;
};

export function CustomViewSurface({
  descriptor,
  surface,
  described,
  actions,
  observations,
  recordId,
  activeId,
  records,
  record,
  onSelect,
}: CustomViewSurfaceProps) {
  const locale = useLocale();
  const dark = useIsDark();
  const recordHref = useRecordHref();
  const act = useAct(described);
  const [container, setContainer] = useState<HTMLElement | null>(null);
  const [ready, setReady] = useState(false);
  const [failure, setFailure] = useState("");
  const [attempt, setAttempt] = useState(0);
  const handleRef = useRef<CustomViewSandboxHandle | null>(null);
  const descriptorRef = useRef(descriptor);
  descriptorRef.current = descriptor;
  const actionsRef = useRef(actions);
  actionsRef.current = actions;
  const describedRef = useRef(described);
  describedRef.current = described;
  const actRef = useRef(act);
  actRef.current = act;
  const onSelectRef = useRef(onSelect);
  onSelectRef.current = onSelect;
  const recordHrefRef = useRef(recordHref);
  recordHrefRef.current = recordHref;

  const runBridgeAction = useCallback(async (req: CustomViewActRequest) => {
    const action = actionsRef.current.find((candidate) => candidate.schema === req.schema);
    if (!action) {
      const denied = new Error(t("You are not authorized to run this action."));
      Object.assign(denied, { code: "POLICY_DENIED" });
      throw denied;
    }
    const targetId = req.id || recordId || "_new";
    const fixedPayload = req.payload ?? {};
    const missingEnterable = action.payload.some(
      (param) => param.required && enterable(param) && !(param.name in fixedPayload),
    );
    const needsDialog = Boolean(
      req.interactive ||
      action.needsApproval ||
      action.ask ||
      missingEnterable,
    );
    if (needsDialog) {
      return new Promise<{ status: string }>((resolve, reject) => {
        const desc = describedRef.current;
        actRef.current.run({
          action,
          described: desc?.entity,
          id: targetId,
          revision: req.expectedRevision,
          fixed: Object.keys(fixedPayload).length > 0 && !missingEnterable ? fixedPayload : undefined,
          prefill: missingEnterable ? fixedPayload : undefined,
          label: t(action.title),
          name: targetId,
          danger: isDangerAction(action),
          reversible: Boolean(action.reverse),
          onDone: () => resolve({ status: "accepted" }),
          onCancel: () => resolve({ status: "canceled" }),
          onRefused: (reason) => {
            if (reason) reject(new Error(reason));
          },
        });
      });
    }
    try {
      const receipt = await send(action, targetId, fixedPayload, req.expectedRevision);
      return { status: "accepted", id: receipt.id, revision: receipt.revision, changeId: receipt.changeId };
    } catch (problem) {
      if (problem instanceof HostRefusal && (problem.reasonCode === "stale_revision" || problem.status === 409) && action.target && targetId && targetId !== "_new") {
        reread();
        let currentRevision: number | undefined;
        let currentValues: Record<string, unknown> | undefined;
        const curDesc = descriptorRef.current;
        const canReadTarget = action.target === curDesc.object || Boolean(curDesc.reads?.includes(action.target));
        if (canReadTarget) {
          try {
            const latest = await request<Api.RecordView>(`/v1/records/${encodeURIComponent(action.target)}/${encodeURIComponent(targetId)}`);
            const kept = latest.record as { revision?: number } | undefined;
            currentRevision = kept?.revision;
            currentValues = Object.fromEntries(
              Object.entries(latest.values ?? {}).map(([k, v]) => [k, plain(v)]),
            );
          } catch {
            currentRevision = undefined;
          }
        }
        const conflict = new Error(reasonOf(problem));
        Object.assign(conflict, {
          code: "STALE_REVISION",
          currentRevision,
          currentValues,
        });
        throw conflict;
      }
      throw problem;
    }
  }, [recordId]);

  useEffect(() => {
    if (!container) return;
    setReady(false);
    setFailure("");
    const handle = mountCustomViewSandbox({
      container,
      descriptor,
      surface,
      locale,
      dark,
      recordId,
      activeId,
      records,
      record,
      observations,
      onAct: runBridgeAction,
      onSelectRecord: (id) => onSelectRef.current?.(id),
      onOpenRecord: (id, typ) => {
        const targetType = typ || descriptor.object;
        if (targetType && id) void navigate(recordHrefRef.current(targetType, id));
      },
      onReady: () => setReady(true),
      onError: (reason) => setFailure(reason),
    });
    handleRef.current = handle;
    return () => {
      handle.destroy();
      if (handleRef.current === handle) handleRef.current = null;
    };
  }, [container, descriptor.package, descriptor.name, descriptor.digest, surface, attempt, runBridgeAction]);

  useEffect(() => {
    handleRef.current?.updateContext({
      locale,
      dark,
      recordId,
      activeId,
      records,
      record,
    });
  }, [locale, dark, recordId, activeId, records, record]);

  return (
    <VStack gap={3} width="100%" height="100%" xstyle={styles.root}>
      {failure && (
        <Banner
          status="error"
          title={t("This custom view could not be loaded")}
          description={failure}
          endContent={<Button label={t("Retry")} variant="ghost" size="sm" onClick={() => setAttempt((n) => n + 1)} />}
        />
      )}
      <Stack xstyle={[styles.stageWrap, surface === "record" ? styles.stageRecord : styles.stageFull]}>
        {!ready && !failure && (
          <VStack gap={2} xstyle={styles.skeletonOverlay}>
            <Skeleton height={36} index={0} />
            <Skeleton height={280} index={1} />
          </VStack>
        )}
        <VStack ref={setContainer} width="100%" height="100%" xstyle={styles.frameHost} />
      </Stack>
      {act.element}
    </VStack>
  );
}

export type CustomViewCanvasPageProps = {
  packageId?: string;
  namespace: string;
  viewName: string;
  title: string;
  object?: string;
};

export function CustomViewCanvasPage({
  packageId,
  namespace,
  viewName,
  title,
  object,
}: CustomViewCanvasPageProps) {
  const gutter = useGutter();
  const viewsRead = useCustomViews(true);
  const entitiesRead = useRead<Api.EntityInfo[]>("/v1/entities");
  const actionsRead = useRead<Api.Action[]>("/v1/actions");
  const observationsRead = useObservations(true);

  const descriptor = useMemo(() => {
    if (viewsRead.status !== "ready") return undefined;
    return viewsRead.data.find(
      (item) =>
        item.name === viewName &&
        ((packageId && item.package === packageId) || item.namespace === namespace),
    ) ?? viewsRead.data.find((item) => item.name === viewName);
  }, [viewsRead, viewName, packageId, namespace]);

  const targetObject = object || descriptor?.object || "";
  const recordsRead = useRead<Api.RecordPage>(
    targetObject ? `/v1/records/${encodeURIComponent(targetObject)}?limit=100&actions=1` : null,
  );

  const entity = useMemo(
    () => (entitiesRead.status === "ready" && targetObject ? entitiesRead.data.find((e) => e.type === targetObject) : undefined),
    [entitiesRead, targetObject],
  );
  const described = useMemo(
    () => (entity && actionsRead.status === "ready" ? describe(entity, actionsRead.data) : undefined),
    [entity, actionsRead],
  );
  const rows = useMemo(
    () => (recordsRead.status === "ready" ? (recordsRead.data.records as Record<string, unknown>[]) : undefined),
    [recordsRead],
  );

  const loading =
    viewsRead.status === "loading" ||
    entitiesRead.status === "loading" ||
    actionsRead.status === "loading" ||
    Boolean(targetObject && recordsRead.status === "loading");

  return (
    <Layout
      height="fill"
      padding={0}
      header={
        <LayoutHeader padding={0} hasDivider>
          <VStack padding={gutter} paddingBlockStart={3} paddingBlockEnd={3}>
            <PageTitle title={descriptor?.title || t(title)} />
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {loading && (
            <VStack gap={2}>
              <Skeleton height={36} index={0} />
              <Skeleton height={320} index={1} />
            </VStack>
          )}
          {!loading && viewsRead.status === "refused" && (
            <EmptyState
              headingLevel={2}
              title={t("You cannot open this custom view")}
              description={viewsRead.reason || t("Ask an administrator of this workspace for access.")}
            />
          )}
          {!loading && viewsRead.status === "error" && (
            <Banner
              status="error"
              title={t("This custom view could not be loaded")}
              description={viewsRead.reason || t("Reload the page to try again.")}
            />
          )}
          {!loading && viewsRead.status === "ready" && !descriptor && (
            <EmptyState
              headingLevel={2}
              title={t("Custom view is unavailable")}
              description={t("The package providing this view is not active or you do not have access to its data.")}
            />
          )}
          {!loading && descriptor && actionsRead.status === "ready" && (
            <CustomViewSurface
              descriptor={descriptor}
              surface="canvas"
              described={described}
              actions={actionsRead.data}
              observations={observationsRead.status === "ready" ? observationsRead.data : undefined}
              records={rows}
            />
          )}
        </LayoutContent>
      }
    />
  );
}
