import { AlertDialog } from "@astryxdesign/core/AlertDialog";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { HStack, Layout, LayoutContent, LayoutFooter, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useEffect, useMemo, useRef, useState } from "react";
import { type Api, request, reread, useRead, reasonOf, send } from "../host";
import { t } from "../i18n";
import { waitPackageReferences } from "../host/packageReadiness";
import { packageInstallIntent, type VersionSelection } from "./packageMarket";
import { type DependencyResolution, filterResolvedDependencyProblems, resolvePackageDependencies } from "./packageDependencies";
import { PackageReviewContent } from "./PackageReviewContent";

type Mode = "install" | "manage";

const emptyDependencies: DependencyResolution = { steps: [], unresolved: [] };

const styles = stylex.create({
  shell: { height: "min(680px, calc(100dvh - 4rem))" },
  depRow: {
    padding: "10px 12px",
    borderRadius: radiusVars["--radius-element"],
    borderWidth: 1,
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-surface"],
  },
});

async function inspectPackage(body: Api.PackageInspectRequest) {
  return request<Api.PackagePreview>("/v1/packages/inspect", { body });
}

export function PackageReview({
  view,
  mode,
  versionSelection,
  close,
  done,
}: {
  view: Api.PackageView;
  mode: Mode;
  versionSelection?: VersionSelection;
  close: () => void;
  done: (installedIds?: string[]) => void;
}) {
  const id = view.descriptor.id;
  const version = view.descriptor.version;
  const review = useRead<Api.PackageReview>(`/v1/packages/${encodeURIComponent(id)}/review?version=${encodeURIComponent(version)}${mode === "manage" ? "&mode=uninstall" : ""}`);
  const preparation = useRead<Api.PackagePreparation>(mode === "install" ? `/v1/packages/${encodeURIComponent(id)}/preparation?version=${encodeURIComponent(version)}` : null);
  const allPackages = useRead<Api.PackageView[]>(mode === "install" ? "/v1/packages" : null);
  const libraries = useRead<Api.PackageLibraryView[]>(mode === "install" ? "/v1/packages/libraries" : null);
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const toast = useToast();
  const [failure, setFailure] = useState("");
  const [progress, setProgress] = useState("");
  const [busy, setBusy] = useState(false);
  const [confirmLoadDemo, setConfirmLoadDemo] = useState(false);
  const [confirmClearDemo, setConfirmClearDemo] = useState(false);
  const [accepted, setAccepted] = useState("");
  const [dependencies, setDependencies] = useState<DependencyResolution>(emptyDependencies);
  const [resolvingDeps, setResolvingDeps] = useState(false);
  const acceptedDeps = useRef(new Set<string>());
  const waiting = accepted === `${id}@${version}`;
  const installed = view.installed;
  const retired = installed?.state === "retired";
  const named = mode === "install" && !installed && !!view.space;
  const [namespace, setNamespace] = useState(view.space ?? "");

  useEffect(() => {
    setNamespace(view.space ?? "");
    setFailure("");
    setProgress("");
    setDependencies(emptyDependencies);
  }, [id, version, view.space]);

  const needsDepResolution = mode === "install"
    && !retired
    && (view.descriptor.requires?.length ?? 0) > 0
    && ((view.precheck.missing?.length ?? 0) > 0 || (view.precheck.problems?.length ?? 0) > 0 || (view.plan.problems?.length ?? 0) > 0);

  useEffect(() => {
    if (!needsDepResolution || allPackages.status !== "ready" || libraries.status !== "ready") {
      if (!needsDepResolution) setDependencies(emptyDependencies);
      return;
    }
    let cancelled = false;
    setResolvingDeps(true);
    void resolvePackageDependencies(view.descriptor, allPackages.data, libraries.data, inspectPackage)
      .then((resolved) => {
        if (!cancelled) setDependencies(resolved);
      })
      .catch(() => {
        if (!cancelled) setDependencies(emptyDependencies);
      })
      .finally(() => {
        if (!cancelled) setResolvingDeps(false);
      });
    return () => {
      cancelled = true;
    };
  }, [allPackages, id, libraries, needsDepResolution, version]);

  const actions = catalog.status === "ready" ? catalog.data : [];
  const importAction = actions.find((action) => action.schema === "platform.package.import");
  const baseInstallAction = actions.find((action) => action.schema === "platform.package.install");
  const baseUpgradeAction = actions.find((action) => action.schema === "platform.package.upgrade");
  const intent = packageInstallIntent(view);
  const installAction = actions.find((action) => action.schema === intent?.schema);
  const drainAction = actions.find((action) => action.schema === "platform.package.drain");
  const retireAction = actions.find((action) => action.schema === "platform.package.retire");
  const loadDemoAction = actions.find((action) => action.schema === "platform.package.load-demo");
  const clearDemoAction = actions.find((action) => action.schema === "platform.package.clear-demo");

  const hasAutoDeps = mode === "install" && dependencies.steps.length > 0 && dependencies.unresolved.length === 0;
  const canRunAutoDeps = !hasAutoDeps || dependencies.steps.every((dep) => {
    if (dep.source === "remote" && !importAction) return false;
    return dep.action === "upgrade" ? Boolean(baseUpgradeAction) : Boolean(baseInstallAction);
  });

  const reviewExtensions = review.status === "ready"
    ? ((review.data.extensions?.length ? review.data.extensions : review.data.impact?.extensions) ?? [])
    : [];
  const incompatibleExtensions = mode === "install"
    ? reviewExtensions
        .filter((ext) => Boolean(ext.issue))
        .map((ext) => `${ext.project ? `${ext.project} (${ext.type})` : ext.type}: ${ext.issue}`)
    : [];

  const rawPlanAndPrecheck = mode === "install"
    ? [...(view.plan.problems ?? []), ...(view.precheck.problems ?? [])]
    : [];
  const filteredPlanAndPrecheck = hasAutoDeps
    ? filterResolvedDependencyProblems(rawPlanAndPrecheck, dependencies.steps)
    : rawPlanAndPrecheck;
  const prepProblems = mode === "install" && (preparation.status === "error" || preparation.status === "refused")
    ? (hasAutoDeps ? filterResolvedDependencyProblems([preparation.reason], dependencies.steps) : [preparation.reason])
    : [];

  const installProblems = mode === "install"
    ? [...new Set([
        ...filteredPlanAndPrecheck,
        ...dependencies.unresolved,
        ...(review.status === "ready" ? review.data.problems ?? [] : review.status === "loading" ? [] : [review.reason]),
        ...incompatibleExtensions,
        ...prepProblems,
      ])]
    : [];

  const manageLoadError = mode === "manage" && (review.status === "error" || review.status === "refused")
    ? review.reason
    : "";
  const uninstallBlockers = mode === "manage" && review.status === "ready"
    ? [...new Set((review.data.problems ?? []).map((problem) => {
        const requiredBy = /^The package (\S+) is still required by (.+)$/.exec(problem);
        return requiredBy
          ? t("The package {pkg} is still required by {by}").replace("{pkg}", requiredBy[1]).replace("{by}", requiredBy[2])
          : t(problem);
      }))]
    : [];

  const setupNotices = mode === "install" && preparation.status === "ready"
    ? [...new Set([
      ...preparation.data.connections.filter((connection) => !connection.ready).map((connection) => `${connection.title}: ${t("Not configured")}`),
      ...preparation.data.ai.filter((requirement) => requirement.problem).map((requirement) => requirement.problem!),
    ])]
    : [];
  const impact = review.status === "ready" ? review.data.impact : undefined;
  const loading = review.status === "loading"
    || catalog.status === "loading"
    || resolvingDeps
    || (mode === "install" && preparation.status === "loading");
  const state = installed?.state ?? "";
  const seedDemoRefs = useMemo(() => {
    return (view.descriptor.blueprint?.seed ?? []).flatMap((raw) => {
      if (!raw || typeof raw !== "object") return [];
      const entry = raw as { type?: string; id?: string; kind?: string };
      if (entry.kind === "data" || !entry.type || !entry.id) return [];
      return [`${entry.type}/${entry.id}`];
    });
  }, [view.descriptor.blueprint?.seed]);
  const { hasDemo, canLoadDemo } = useMemo(() => {
    if (mode !== "manage" || !installed || state !== "active" || seedDemoRefs.length === 0) {
      return { hasDemo: false, canLoadDemo: false };
    }
    const ownedCounts = new Map<string, number>();
    for (const out of impact?.outputs ?? []) {
      if (out.resource.kind === "object") {
        ownedCounts.set(out.resource.name, out.records);
      }
    }
    const ownedDemoTypes = [...new Set(seedDemoRefs.map((ref) => ref.split("/")[0]).filter((typ) => ownedCounts.has(typ)))];
    const anyOwnedEmpty = review.status === "ready" && ownedDemoTypes.length > 0 && ownedDemoTypes.some((typ) => (ownedCounts.get(typ) ?? 0) === 0);
    const allOwnedEmpty = review.status === "ready" && ownedDemoTypes.length > 0 && ownedDemoTypes.every((typ) => (ownedCounts.get(typ) ?? 0) === 0);
    const missingRefs = seedDemoRefs.some((ref) => !(installed.demoRecords ?? []).includes(ref));
    return {
      hasDemo: Boolean(installed.demoRecords?.length && !installed.demoCleared && !allOwnedEmpty),
      canLoadDemo: Boolean(installed.demoCleared || missingRefs || anyOwnedEmpty),
    };
  }, [impact?.outputs, installed, mode, review.status, seedDemoRefs, state]);

  const runDemoAction = async (kind: "load" | "clear") => {
    const act = kind === "load" ? loadDemoAction : clearDemoAction;
    if (!act) return;
    setBusy(true);
    setFailure("");
    try {
      await send(act, id, { id });
      if (kind === "load") setConfirmLoadDemo(false);
      else setConfirmClearDemo(false);
      reread();
      toast({ body: t(kind === "load" ? "Demo data loaded" : "Demo data cleared") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };
  const primaryLabel = hasAutoDeps && intent?.schema === "platform.package.upgrade" ? t("Upgrade dependencies and continue")
    : hasAutoDeps && intent?.schema === "platform.package.install" ? t("Install dependencies and continue")
    : t(intent?.label ?? "Manage installation");

  const run = async (action: Api.Action | undefined, payload: Record<string, unknown>) => {
    if (!action && !waiting) return;
    setBusy(true);
    setFailure("");
    setProgress("");
    const installedDepIds: string[] = [];
    try {
      if (mode === "install" && !waiting && hasAutoDeps) {
        for (let i = 0; i < dependencies.steps.length; i++) {
          const dep = dependencies.steps[i];
          const label = `${t(dep.title)} (${dep.id} · ${dep.version})`;
          setProgress(t("Installing required package ({current}/{total}): {pkg}")
            .replace("{current}", String(i + 1))
            .replace("{total}", String(dependencies.steps.length))
            .replace("{pkg}", label));
          if (!acceptedDeps.current.has(`${dep.id}@${dep.version}`)) {
            if (dep.source === "remote") {
              if (!importAction || !dep.digest) throw new Error(t("The reviewed package is unavailable; inspect it again"));
              await send(importAction, dep.id, { id: dep.id, digest: dep.digest });
            }
            const depAction = dep.action === "upgrade" ? baseUpgradeAction : baseInstallAction;
            if (!depAction) throw new Error(t("Install package"));
            await send(depAction, dep.id, { id: dep.id, version: dep.version });
            acceptedDeps.current.add(`${dep.id}@${dep.version}`);
          }
          await waitPackageReferences(dep.id, dep.version);
          if (!installedDepIds.includes(dep.id)) installedDepIds.push(dep.id);
        }
      }
      setProgress("");
      if (!waiting && action) {
        await send(action, id, payload);
        if (mode === "install") setAccepted(`${id}@${version}`);
      }
      if (mode === "install") {
        setProgress(t("Preparing reference records…"));
        await waitPackageReferences(id, version);
      }
      reread();
      done(mode === "install" ? [...installedDepIds, id] : undefined);
    } catch (problem) {
      setFailure(reasonOf(problem));
      setBusy(false);
    } finally {
      setProgress("");
    }
  };

  return (
    <Dialog isOpen onOpenChange={close} width={800} padding={0} purpose="form">
      <VStack xstyle={styles.shell}>
        <Layout
          height="fill"
          padding={0}
          header={
            <LayoutHeader padding={4} hasDivider>
              <DialogHeader title={`${mode === "install" ? t("Review and install") : t("Manage installation")}: ${t(view.descriptor.title || id)}`} onOpenChange={close} />
            </LayoutHeader>
          }
          content={
            <LayoutContent isScrollable padding={5}>
              <VStack gap={5}>
                {versionSelection && <Selector label={t("Version")} value={versionSelection.value} options={versionSelection.options} onChange={versionSelection.onChange} isDisabled={busy} />}
                {failure && <Banner status="error" title={t("Not done")} description={failure} />}
                {progress && <Banner status="info" title={progress} />}
                {busy && waiting && !progress && <Banner status="info" title={t("Preparing reference records…")} />}
                {loading && <Text type="supporting" color="secondary">{t("Loading…")}</Text>}
                {hasAutoDeps && (
                  <VStack gap={3}>
                    <Banner
                      status="info"
                      title={t("Required packages will be installed first")}
                      description={t("The following prerequisite packages will be verified and installed in order before adding this package.")}
                    />
                    {dependencies.steps.map((dep, index) => (
                      <HStack key={`${dep.id}@${dep.version}`} gap={3} vAlign="center" xstyle={styles.depRow}>
                        <StackItem size="fill">
                          <Text type="body" weight="medium">{index + 1}. {t(dep.title)} ({dep.id} · {dep.version})</Text>
                        </StackItem>
                      </HStack>
                    ))}
                  </VStack>
                )}
                {mode === "install" && installProblems.length > 0 && (
                  <Banner status="error" title={t("This version cannot be used as it stands")} description={installProblems.join(" · ")} />
                )}
                {manageLoadError && (
                  <Banner status="error" title={t("This list could not be loaded")} description={manageLoadError} />
                )}
                {uninstallBlockers.length > 0 && (
                  <Banner status="info" title={t("Cannot uninstall while in use")} description={uninstallBlockers.join(" · ")} />
                )}
                {setupNotices.length > 0 && (
                  <Banner status="warning" title={t("Configuration needed after installation")} description={setupNotices.join(" · ")} />
                )}
                {named && (
                  <TextInput label={t("Project API name")} isRequired value={namespace} onChange={setNamespace}
                    description={t("The managed project, its types and its actions take this name. Choose another when this tenant already has a project with it.")} />
                )}
                <PackageReviewContent view={view} mode={mode} review={review} preparation={preparation} />
              </VStack>
            </LayoutContent>
          }
          footer={
            <LayoutFooter padding={4} hasDivider>
              <HStack gap={2} vAlign="center">
                {mode === "manage" && canLoadDemo && loadDemoAction && (
                  <Button label={t("Load demo data")} variant="secondary" isDisabled={busy || loading} onClick={() => setConfirmLoadDemo(true)} />
                )}
                {mode === "manage" && hasDemo && clearDemoAction && (
                  <Button label={t("Clear demo data")} variant="ghost" isDisabled={busy || loading} onClick={() => setConfirmClearDemo(true)} />
                )}
                <StackItem size="fill" />
                <Button label={t("Cancel")} variant="secondary" onClick={close} />
                {mode === "install" && (
                  <Button
                    label={waiting ? t("Check readiness") : primaryLabel}
                    variant="primary"
                    isDisabled={busy || (!waiting && (loading || !installAction || !canRunAutoDeps || (!retired && installed?.version === version) || installProblems.length > 0 || (named && !namespace)))}
                    onClick={() => run(installAction, named ? { id, version, namespace } : { id, version })}
                  />
                )}
                {mode === "manage" && state !== "draining" && state !== "retired" && (
                  <Button label={t("Mark for uninstall")} variant="secondary"
                    isDisabled={busy || loading || !drainAction || review.status !== "ready" || uninstallBlockers.length > 0 || (impact?.dependencies.length ?? 0) > 0}
                    onClick={() => run(drainAction, { id })} />
                )}
                {mode === "manage" && state !== "retired" && (
                  <Button label={t("Retire package")} variant="destructive" isDisabled={busy || loading || !retireAction || state !== "draining" || Boolean(manageLoadError) || uninstallBlockers.length > 0} onClick={() => run(retireAction, { id })} />
                )}
              </HStack>
            </LayoutFooter>
          }
        />
      </VStack>
      <AlertDialog
        isOpen={confirmLoadDemo}
        title={t("Load demo data for {app}?").replace("{app}", t(view.descriptor.title || id))}
        description={t("This loads the sample records shipped with this app. Existing records you created stay untouched.")}
        cancelLabel={t("Cancel")}
        actionLabel={t("Load demo data")}
        isActionLoading={busy}
        onOpenChange={(open) => !open && !busy && setConfirmLoadDemo(false)}
        onAction={() => void runDemoAction("load")}
      />
      <AlertDialog
        isOpen={confirmClearDemo}
        title={t("Clear demo data for {app}?").replace("{app}", t(view.descriptor.title || id))}
        description={t("This archives the sample records installed with this app. Your settings, reference data, and any records you created stay.")}
        cancelLabel={t("Cancel")}
        actionLabel={t("Clear demo data")}
        actionVariant="destructive"
        isActionLoading={busy}
        onOpenChange={(open) => !open && !busy && setConfirmClearDemo(false)}
        onAction={() => void runDemoAction("clear")}
      />
    </Dialog>
  );
}
