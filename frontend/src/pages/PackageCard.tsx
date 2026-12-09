import { Button } from "@astryxdesign/core/Button";
import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { Card } from "@astryxdesign/core/Card";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Token } from "@astryxdesign/core/Token";
import { Text } from "@astryxdesign/core/Text";
import { colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import {
  ArchiveBoxIcon,
  CheckBadgeIcon,
  CloudArrowDownIcon,
  CubeIcon,
  PuzzlePieceIcon,
  Squares2X2Icon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import type { Api } from "../host";
import { t, useLocale } from "../i18n";
import { iconOf } from "./icons";
import { isOfficialPackageOrigin, type MarketVersion, type MarketProduct, type MarketStatus } from "./packageMarket";

const styles = stylex.create({
  action: { flexShrink: 0 },
  badgeGroup: { flexShrink: 0 },
  slugWrap: { minWidth: 0, textAlign: "end" },
  cover: (src: string) => ({
    width: "32%",
    minWidth: 88,
    maxWidth: 124,
    aspectRatio: "4 / 3",
    flexShrink: 0,
    backgroundImage: "url(" + JSON.stringify(src) + ")",
    backgroundPosition: "center",
    backgroundSize: "cover",
    backgroundRepeat: "no-repeat",
    borderRadius: radiusVars["--radius-element"],
  }),
  iconBox: {
    width: 36,
    height: 36,
    flexShrink: 0,
    alignItems: "center",
    justifyContent: "center",
    backgroundColor: colorVars["--color-background-muted"],
    borderRadius: radiusVars["--radius-element"],
  },
});

const listingLabels: Record<string, string> = {
  general: "General", manufacturing: "Manufacturing", retail: "Retail", distribution: "Distribution", hospitality: "Hospitality",
  healthcare: "Healthcare", education: "Education", finance: "Finance", "professional-services": "Professional services",
  construction: "Construction", "real-estate": "Real estate", energy: "Energy", logistics: "Logistics", agriculture: "Agriculture",
  nonprofit: "Nonprofit", "public-sector": "Public sector", sales: "Sales", marketing: "Marketing", service: "Service", hr: "HR",
  payroll: "Payroll", accounting: "Accounting", inventory: "Inventory", purchasing: "Purchasing", production: "Production",
  projects: "Project management", assets: "Assets", maintenance: "Maintenance", quality: "Quality", learning: "Learning",
  knowledge: "Knowledge management", lending: "Lending", operations: "Business operations", "master-data": "Master data",
};

export const packageKinds = ["application", "master-data", "capability", "extension"];
const kindLabels: Record<string, string> = {
  application: "Application package", "master-data": "Master data package", capability: "Capability package", extension: "Extension package",
};
const kindPlaces: Record<string, string> = {
  application: "Adds an application to the rail.",
  "master-data": "Appears in the shared Master data center; no separate app is added.",
  capability: "Bind an implementation under Admin → Capabilities; applications that use it then show its actions.",
  extension: "Adds fields, actions or views inside the application it extends.",
};

export function kindLabel(kind: string) {
  return t(kindLabels[kind] ?? kind);
}

export function kindPlace(kind: string) {
  return kindPlaces[kind] ? t(kindPlaces[kind]) : "";
}

export function listingLabel(value: string) {
  return t(listingLabels[value] ?? value);
}

export function sourceMeta(source: string, origin?: string): { label: string; color: "green" | "blue" | "purple" | "gray"; icon: typeof CheckBadgeIcon } {
  if (source === "index") return { label: t("Built-in index"), color: "green", icon: CheckBadgeIcon };
  if (source === "product") return { label: t("Product version"), color: "blue", icon: CubeIcon };
  if (source === "imported" && isOfficialPackageOrigin(origin)) return { label: t("Official library"), color: "green", icon: CheckBadgeIcon };
  if (source === "imported") return { label: t("Local library"), color: "purple", icon: ArchiveBoxIcon };
  if (source === "installed") return { label: t("Installed"), color: "green", icon: CheckBadgeIcon };
  return { label: t("Retained"), color: "gray", icon: ArchiveBoxIcon };
}

export function packageCounts(view: Api.PackageView) {
  const apps = (view.descriptor.blueprint?.roots ?? []).filter((root) => root.kind === "app").length;
  const plugins = (view.descriptor.contributions ?? []).length + (view.descriptor.capabilities ?? []).length;
  return { apps, plugins };
}

function packageIcon(view: Api.PackageView) {
  const { blueprint } = view.descriptor;
  const root = blueprint?.roots.find(ref => ref.kind === "app");
  const asset = root && blueprint?.assets.find(({ ref }) => ref.kind === root.kind && ref.app === root.app && ref.name === root.name);
  const body = asset?.body as { icon?: string } | undefined;
  const counts = packageCounts(view);
  const fallback = counts.apps > 0 && counts.plugins > 0 ? Squares2X2Icon : counts.plugins > 0 ? PuzzlePieceIcon : CubeIcon;
  return iconOf(body?.icon, fallback);
}

function PackageSummary({ cover, summary }: { cover?: string; summary: string }) {
  return (
    <HStack gap={3} vAlign="start">
      {cover && <Card variant="transparent" padding={0} xstyle={styles.cover(cover)} />}
      <StackItem size="fill">
        <Text type="supporting" color="secondary" maxLines={2}>{summary}</Text>
      </StackItem>
    </HStack>
  );
}

export function PackageCard({
  product,
  candidate,
  status,
  onSelect,
}: {
  product: MarketProduct;
  candidate: MarketVersion;
  status: MarketStatus;
  onSelect: () => void;
}) {
  const locale = useLocale();
  const view = "view" in candidate ? candidate.view : undefined;
  const entry = candidate.entry;
  const descriptor = view?.descriptor ?? entry!;
  const localized = !view && locale === "zh-CN" ? entry?.locales?.["zh-CN"] : undefined;
  const { id, version, title, description } = descriptor;
  const display = localized?.title || t(title || id);
  const summary = localized?.description || (description ? t(description) : `${display} (${id})`);
  const listing = entry?.listing;
  const source = "view" in candidate
    ? sourceMeta(candidate.view.source, candidate.view.origin)
    : { label: candidate.library.builtin ? t("Official library") : (candidate.library.title || candidate.library.url), icon: candidate.library.builtin ? CheckBadgeIcon : CloudArrowDownIcon, color: candidate.library.builtin ? "green" : "gray" };
  const kind = view?.kind ?? entry?.kind;
  const icon = view ? packageIcon(view) : iconOf(listing?.icon, kind === "capability" ? PuzzlePieceIcon : CubeIcon);
  const installed = product.installed;
  const retired = installed?.state === "retired";
  const actionLabel = status === "updates" ? t("Upgrade") : status === "installed" ? t("Manage") : retired && installed?.version === version ? t("Reinstall") : t("Install");
  const counts = view ? packageCounts(view) : undefined;
  const parts = counts ? [
    counts.apps > 0 ? `${counts.apps} ${counts.apps === 1 ? t("app root") : t("app roots")}` : "",
    counts.plugins > 0 ? `${counts.plugins} ${counts.plugins === 1 ? t("plugin capability") : t("plugin capabilities")}` : "",
  ].filter(Boolean) : [];
  const otherVersions = new Set(product.versions.map(v => v.version)).size - 1;
  return (
    <VStack role="listitem" height="100%">
      <ClickableCard label={display} elevation="none" padding={4} height="100%" onClick={onSelect}>
        <VStack gap={3} height="100%">
          <HStack gap={3} vAlign="start">
            <VStack xstyle={styles.iconBox}><Icon icon={icon} size="md" color="secondary" /></VStack>
            <StackItem size="fill">
              <VStack gap={0.5}>
                <Text type="body" weight="medium" maxLines={1}>{display}</Text>
                <HStack gap={1.5} vAlign="center">
                  <Icon icon={source.icon} size="xsm" color={source.color === "green" ? "success" : "secondary"} />
                  <Text type="supporting" color="secondary" maxLines={1}>{source.label}</Text>
                  {installed && !retired && <><StatusDot variant="success" label={t("Installed")} /><Text type="supporting" color="secondary" maxLines={1}>{installed.version}</Text></>}
                  {retired && <><StatusDot variant="neutral" label={t("Retired")} /><Text type="supporting" color="secondary" maxLines={1}>{t("Retired")}</Text></>}
                </HStack>
              </VStack>
            </StackItem>
            <Button label={actionLabel} variant="secondary" size="sm" xstyle={styles.action} onClick={onSelect} />
          </HStack>
          <PackageSummary cover={product.cover ?? listing?.cover} summary={summary} />
          <StackItem size="fill" />
          <VStack gap={2}>
            <HStack gap={1.5} vAlign="center" wrap="wrap">
              {kind && <Token label={kindLabel(kind)} color="gray" size="sm" />}
              {listing?.stage === "stable" && <Token label={t("Stable")} color="green" size="sm" />}
              {listing?.stage === "test" && <Token label={t("Test")} color="orange" size="sm" />}
              {listing?.stage === "preview" && <Token label={t("Preview")} color="blue" size="sm" />}
              {[...new Set([...(listing?.industries ?? []), ...(listing?.domains ?? listing?.capabilities ?? [])])].slice(0, 3).map(value => <Token key={value} label={listingLabel(value)} color="gray" size="sm" />)}
              {parts.length > 0 && <Text type="supporting" color="secondary" maxLines={1}>{parts.join(" · ")}</Text>}
            </HStack>
            <HStack gap={2} vAlign="center">
              {listing?.source?.relation === "redesign" && <Text type="supporting" color="secondary" maxLines={1}>{t("Redesigned after {app}").replace("{app}", listing.source.app)}</Text>}
              <StackItem size="fill" />
              <Text type="supporting" color="secondary" hasTabularNumbers maxLines={1}>{id} · {version}{otherVersions > 0 ? ` (+${otherVersions})` : ""}</Text>
            </HStack>
          </VStack>
        </VStack>
      </ClickableCard>
    </VStack>
  );
}
