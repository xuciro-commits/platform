import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { HStack, Layout, LayoutContent, LayoutFooter, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { RadioList, RadioListItem } from "@astryxdesign/core/RadioList";
import { Selector } from "@astryxdesign/core/Selector";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Step, Stepper } from "@astryxdesign/core/Stepper";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import * as stylex from "@stylexjs/stylex";
import { useEffect, useMemo, useRef, useState } from "react";
import {
  type Api,
  createWorkspace,
  endSession,
  reasonOf,
  reviewOnboardingPackage,
  startSession,
  useRead,
  useSession,
} from "../host";
import { currentLanguage, setLanguage, setTimeZone, t } from "../i18n";
import { navigate, useSearch } from "../router";
import { ImportWorkspaceDialog } from "./ImportWorkspaceDialog";

const SLUG_PATTERN = /^[a-z][a-z0-9-]{1,31}$/;

const COMMON_TIMEZONES = [
  "UTC",
  "Asia/Shanghai",
  "Asia/Singapore",
  "Asia/Tokyo",
  "Europe/London",
  "Europe/Berlin",
  "America/New_York",
  "America/Chicago",
  "America/Denver",
  "America/Los_Angeles",
];

const styles = stylex.create({
  footerZone: { flexBasis: 0 },
});

function deriveSlug(raw: string) {
  const cleaned = raw
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9-]+/g, "-")
    .replace(/-+/g, "-")
    .replace(/^-|-$/g, "");
  if (!cleaned) return "";
  const prefixed = /^[a-z]/.test(cleaned) ? cleaned : `ws-${cleaned}`;
  const trimmed = prefixed.slice(0, 32).replace(/-$/g, "");
  return SLUG_PATTERN.test(trimmed) ? trimmed : "";
}

function defaultBrowserLanguage() {
  if (typeof navigator !== "undefined" && navigator.language.toLowerCase().startsWith("zh")) {
    return "zh-CN";
  }
  return currentLanguage() === "zh-CN" ? "zh-CN" : "en";
}

function defaultBrowserTimezone() {
  try {
    const resolved = Intl.DateTimeFormat().resolvedOptions().timeZone;
    if (resolved) return resolved;
  } catch {}
  return "UTC";
}

function newIdempotencyKey() {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return crypto.randomUUID();
  }
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}

function localizedOptionText(option: Api.OnboardingPackageOption, lang: string) {
  const locale = lang === "zh-CN" ? (option.locales?.["zh-CN"] ?? option.locales?.zh) : undefined;
  return {
    title: locale?.title || t(option.title || option.id),
    description: locale?.description || (option.description ? t(option.description) : ""),
  };
}

export function OnboardingWizard({ email, onCancel }: { email?: string; onCancel?: () => void }) {
  const session = useSession();
  const search = useSearch();
  const libraryUrl = useMemo(() => new URLSearchParams(search).get("library") ?? "", [search]);
  const isNarrow = useMediaQuery("(max-width: 640px)");

  const catalogPath = `/v1/onboarding/packages${libraryUrl ? `?libraryUrl=${encodeURIComponent(libraryUrl)}` : ""}`;
  const catalog = useRead<Api.OnboardingCatalogAnswer>(session ? catalogPath : null);

  const nameRef = useRef<HTMLInputElement>(null);
  const slugRef = useRef<HTMLInputElement>(null);

  const [step, setStep] = useState(0);
  const [importing, setImporting] = useState(false);
  const [attempted, setAttempted] = useState<ReadonlySet<number>>(new Set());
  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  const [slugTouched, setSlugTouched] = useState(false);
  const [wsLanguage, setWsLanguage] = useState(defaultBrowserLanguage);
  const [wsTimezone, setWsTimezone] = useState(defaultBrowserTimezone);
  const [selectedPkgId, setSelectedPkgId] = useState<string | undefined>(undefined);
  const [review, setReview] = useState<Api.OnboardingPackageReviewAnswer>();
  const [reviewLoading, setReviewLoading] = useState(false);
  const [reviewError, setReviewError] = useState("");
  const [busy, setBusy] = useState(false);
  const [submitError, setSubmitError] = useState("");
  const idempotencyRef = useRef<{ signature: string; key: string }>({ signature: "", key: "" });

  const packages = catalog.status === "ready" ? catalog.data.packages : [];
  const preselectedId = catalog.status === "ready" ? (catalog.data.preselectedId ?? "") : "";
  const effectivePkgId = selectedPkgId ?? preselectedId;
  const selectedPkg = useMemo(
    () => packages.find((item) => item.id === effectivePkgId),
    [packages, effectivePkgId],
  );

  useEffect(() => {
    if (catalog.status === "ready" && selectedPkgId === undefined) {
      setSelectedPkgId(catalog.data.preselectedId ?? "");
    }
  }, [catalog, selectedPkgId]);

  useEffect(() => {
    if (!selectedPkg) {
      setReview(undefined);
      setReviewError("");
      setReviewLoading(false);
      return;
    }
    let cancelled = false;
    setReviewLoading(true);
    setReviewError("");
    void reviewOnboardingPackage({
      id: selectedPkg.id,
      version: selectedPkg.version,
      url: selectedPkg.url,
      sha256: selectedPkg.sha256,
      libraryUrl: libraryUrl || undefined,
    })
      .then((ans) => {
        if (!cancelled) {
          setReview(ans);
          setReviewLoading(false);
        }
      })
      .catch((problem) => {
        if (!cancelled) {
          setReview(undefined);
          setReviewError(reasonOf(problem));
          setReviewLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [selectedPkg, libraryUrl]);

  const timezones = useMemo(() => {
    const all = new Set([wsTimezone, ...COMMON_TIMEZONES]);
    return [...all].filter(Boolean).map((tz) => ({ value: tz, label: tz }));
  }, [wsTimezone]);

  const steps = [
    { label: t("Workspace") },
    { label: t("Starter app") },
    { label: t("Review") },
  ];

  const errorsByStep = useMemo<Array<Record<string, string>>>(() => {
    const first: Record<string, string> = {};
    if (!name.trim()) {
      first.name = t("Enter a workspace name.");
    }
    if (slug.trim() && !SLUG_PATTERN.test(slug.trim())) {
      first.slug = t("Use 2 to 32 lowercase letters, numbers and hyphens, starting with a letter.");
    }
    const second: Record<string, string> = {};
    if (catalog.status === "error" || catalog.status === "refused") {
      second.starter = catalog.reason;
    }
    const third: Record<string, string> = {};
    if (selectedPkg && reviewError) {
      third.review = reviewError;
    } else if (selectedPkg && (review?.problems?.length ?? 0) > 0) {
      third.review = review!.problems!.join(" · ");
    }
    return [first, second, third];
  }, [name, slug, catalog, selectedPkg, reviewError, review]);

  const shownErrors = (index: number) => (attempted.has(index) ? errorsByStep[index] : {});
  const currentErrors = shownErrors(step);
  const isLastStep = step === steps.length - 1;

  const markAttempted = (index: number) => setAttempted((prev) => new Set(prev).add(index));

  const getOrCreateKey = () => {
    const signature = JSON.stringify([
      name.trim(),
      slug.trim(),
      wsLanguage,
      wsTimezone,
      selectedPkg?.id ?? "",
      selectedPkg?.version ?? "",
      selectedPkg?.url ?? "",
      selectedPkg?.sha256 ?? "",
    ]);
    if (idempotencyRef.current.signature !== signature || !idempotencyRef.current.key) {
      idempotencyRef.current = { signature, key: newIdempotencyKey() };
    }
    return idempotencyRef.current.key;
  };

  const finishCreation = async () => {
    if (!session || busy) return;
    if (selectedPkg && reviewLoading) return;
    setBusy(true);
    setSubmitError("");
    try {
      const created = await createWorkspace({
        idempotencyKey: getOrCreateKey(),
        id: slug.trim() || undefined,
        name: name.trim(),
        language: wsLanguage,
        timezone: wsTimezone,
        packageId: selectedPkg?.id || undefined,
        packageVersion: selectedPkg?.version || undefined,
        packageUrl: selectedPkg?.url || undefined,
        packageSha256: selectedPkg?.sha256 || undefined,
        libraryUrl: libraryUrl || undefined,
      });
      setLanguage(created.language);
      setTimeZone(created.timezone);
      startSession({ token: session.token, tenant: created.id });
      void navigate("/", null, true);
    } catch (problem) {
      setSubmitError(reasonOf(problem));
      setBusy(false);
    }
  };

  const goNext = () => {
    markAttempted(step);
    const [firstProblem] = Object.keys(errorsByStep[step]);
    if (firstProblem) {
      if (firstProblem === "name") nameRef.current?.focus();
      if (firstProblem === "slug") slugRef.current?.focus();
      return;
    }
    if (!isLastStep) {
      setSubmitError("");
      setStep((current) => current + 1);
      return;
    }
    void finishCreation();
  };

  const goTo = (index: number) => {
    if (busy) return;
    if (index > step) {
      markAttempted(step);
      if (Object.keys(errorsByStep[step]).length > 0) return;
    }
    setSubmitError("");
    setStep(index);
  };

  const languageLabel = wsLanguage === "zh-CN" ? t("Simplified Chinese") : t("English");

  return (
    <>
    <Layout
      height="fill"
      contentWidth={720}
      padding={5}
      defaultHasDividers
      header={
        <LayoutHeader hasDivider={false}>
          <VStack gap={isNarrow ? 3 : 5}>
            <HStack gap={3} vAlign="center">
              <StackItem size="fill">
                <Heading level={1}>{t("Create workspace")}</Heading>
              </StackItem>
              <Button label={t("Import workspace")} variant="secondary" isDisabled={busy} onClick={() => setImporting(true)} />
              {onCancel ? (
                <Button label={t("Cancel")} variant="ghost" isDisabled={busy} onClick={onCancel} />
              ) : (
                <Button label={t("Sign out")} variant="ghost" isDisabled={busy} onClick={endSession} />
              )}
            </HStack>
            <Stepper
              activeStep={step}
              orientation="horizontal"
              onStepClick={goTo}
              label={t("Create workspace")}
              density="balanced"
              indicatorPosition="on-track"
            >
              {steps.map((item, index) => (
                <Step
                  key={item.label}
                  step={index}
                  label={item.label}
                  status={Object.keys(shownErrors(index)).length > 0 ? "error" : undefined}
                />
              ))}
            </Stepper>
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent>
          {step === 0 && (
            <VStack gap={5}>
              <VStack gap={1}>
                <Heading level={2}>{t("Workspace details")}</Heading>
                <Text type="supporting" color="secondary">
                  {t("Name your workspace and set the default language and timezone for your team.")}
                </Text>
              </VStack>
              <FormLayout defaultOptionality="optional">
                <TextInput
                  label={t("Workspace name")}
                  ref={nameRef}
                  isRequired
                  value={name}
                  onChange={(next) => {
                    setName(next);
                    if (!slugTouched) setSlug(deriveSlug(next));
                  }}
                  placeholder={t("Acme Manufacturing")}
                  status={currentErrors.name ? { type: "error", message: currentErrors.name } : undefined}
                />
                <TextInput
                  label={t("Workspace URL")}
                  ref={slugRef}
                  value={slug}
                  onChange={(next) => {
                    setSlugTouched(true);
                    setSlug(next.toLowerCase());
                  }}
                  placeholder={t("acme")}
                  description={t("Leave empty to generate a workspace identifier automatically.")}
                  status={currentErrors.slug ? { type: "error", message: currentErrors.slug } : undefined}
                />
                <Selector
                  label={t("Default language")}
                  value={wsLanguage}
                  onChange={(next) => {
                    setWsLanguage(next);
                    setLanguage(next);
                  }}
                  options={[
                    { value: "zh-CN", label: t("Simplified Chinese") },
                    { value: "en", label: t("English") },
                  ]}
                />
                <Selector
                  label={t("Timezone")}
                  value={wsTimezone}
                  onChange={setWsTimezone}
                  options={timezones}
                />
              </FormLayout>
            </VStack>
          )}

          {step === 1 && (
            <VStack gap={5}>
              <VStack gap={1}>
                <Heading level={2}>{t("Choose a starter app")}</Heading>
                <Text type="supporting" color="secondary">
                  {t("Starter applications install from the marketplace with their required master-data packages. You can install more later.")}
                </Text>
              </VStack>
              {catalog.status === "loading" && <Skeleton height={160} />}
              {(catalog.status === "error" || catalog.status === "refused") && (
                <Banner status="error" title={t("Marketplace catalog unavailable")} description={catalog.reason} />
              )}
              {catalog.status === "ready" && (
                <FormLayout defaultOptionality="optional">
                  <RadioList
                    label={t("Starter app")}
                    value={effectivePkgId}
                    onChange={(next) => {
                      setSelectedPkgId(next);
                      setSubmitError("");
                    }}
                  >
                    {packages.map((pkg) => {
                      const text = localizedOptionText(pkg, wsLanguage);
                      const label = pkg.id === preselectedId
                        ? `${text.title} · ${pkg.version} (${t("Recommended")})`
                        : `${text.title} · ${pkg.version}`;
                      return (
                        <RadioListItem
                          key={pkg.id}
                          value={pkg.id}
                          label={label}
                          description={text.description}
                        />
                      );
                    })}
                    <RadioListItem
                      value=""
                      label={t("Blank workspace")}
                      description={t("Start with platform essentials only and install packages later from Marketplace.")}
                    />
                  </RadioList>
                </FormLayout>
              )}
            </VStack>
          )}

          {step === 2 && (
            <VStack gap={5}>
              <VStack gap={1}>
                <Heading level={2}>{t("Review and create")}</Heading>
                <Text type="supporting" color="secondary">
                  {t("Creating the workspace, installing the starter package and granting administrator access run as one idempotent sequence.")}
                </Text>
              </VStack>
              {submitError && <Banner status="error" title={t("Not done")} description={submitError} />}
              {currentErrors.review && <Banner status="error" title={t("This version cannot be used as it stands")} description={currentErrors.review} />}
              <MetadataList orientation="vertical">
                <MetadataListItem label={t("Workspace name")}>
                  {name.trim() || "—"}
                </MetadataListItem>
                <MetadataListItem label={t("Workspace URL")}>
                  {slug.trim() || t("Generated automatically")}
                </MetadataListItem>
                <MetadataListItem label={t("Default language")}>
                  {languageLabel}
                </MetadataListItem>
                <MetadataListItem label={t("Timezone")}>
                  {wsTimezone}
                </MetadataListItem>
                {email && (
                  <MetadataListItem label={t("Administrator")}>
                    {email}
                  </MetadataListItem>
                )}
                <MetadataListItem label={t("Starter app")}>
                  {selectedPkg
                    ? `${localizedOptionText(selectedPkg, wsLanguage).title} (${selectedPkg.id} · ${selectedPkg.version})`
                    : t("Blank workspace")}
                </MetadataListItem>
              </MetadataList>
              {selectedPkg && (
                <>
                  <Divider />
                  <VStack gap={2}>
                    <Heading level={3}>{t("Marketplace review")}</Heading>
                    {reviewLoading && <Skeleton height={88} />}
                    {!reviewLoading && reviewError && (
                      <Banner status="error" title={t("Package review failed")} description={reviewError} />
                    )}
                    {!reviewLoading && review && (
                      <MetadataList orientation="vertical">
                        <MetadataListItem label={t("Applications")}>
                          {review.applications.length > 0 ? review.applications.map((item) => t(item)).join(", ") : selectedPkg.title}
                        </MetadataListItem>
                        <MetadataListItem label={t("Roles")}>
                          {review.roles.length > 0 ? review.roles.join(", ") : t("Workspace administrator")}
                        </MetadataListItem>
                        <MetadataListItem label={t("Dependencies")}>
                          {review.dependencies.length > 0
                            ? review.dependencies.map((dep) => `${t(dep.title)} (${dep.id} · ${dep.version})`).join(", ")
                            : t("None")}
                        </MetadataListItem>
                        {review.sha256 && (
                          <MetadataListItem label={t("File SHA-256")}>
                            <Text type="code" color="secondary">{review.sha256}</Text>
                          </MetadataListItem>
                        )}
                      </MetadataList>
                    )}
                  </VStack>
                </>
              )}
            </VStack>
          )}
        </LayoutContent>
      }
      footer={
        <LayoutFooter>
          <HStack gap={3} vAlign="center">
            <StackItem size="fill" xstyle={styles.footerZone} />
            <Text type="supporting" color="secondary">
              {t("Step {current} of {total}")
                .replace("{current}", String(step + 1))
                .replace("{total}", String(steps.length))}
            </Text>
            <StackItem size="fill" xstyle={styles.footerZone}>
              <HStack gap={3} hAlign="end">
                <Button
                  label={t("Back")}
                  variant="secondary"
                  isDisabled={step === 0 || busy}
                  onClick={() => {
                    setSubmitError("");
                    setStep((current) => Math.max(0, current - 1));
                  }}
                />
                <Button
                  label={isLastStep ? t("Create workspace") : t("Continue")}
                  variant="primary"
                  isLoading={busy}
                  isDisabled={
                    busy ||
                    (step === 1 && catalog.status === "loading") ||
                    (isLastStep && Boolean(selectedPkg) && (reviewLoading || Boolean(reviewError) || (review?.problems?.length ?? 0) > 0))
                  }
                  onClick={goNext}
                />
              </HStack>
            </StackItem>
          </HStack>
        </LayoutFooter>
      }
    />
    {importing && <ImportWorkspaceDialog onClose={() => setImporting(false)} />}
    </>
  );
}
