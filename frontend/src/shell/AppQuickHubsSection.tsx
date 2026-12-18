import { Divider } from "@astryxdesign/core/Divider";
import { VStack } from "@astryxdesign/core/Stack";
import { SideNavItem, SideNavSection } from "@astryxdesign/core/SideNav";
import { FolderIcon, StarIcon } from "@heroicons/react/24/outline";
import { useMemo } from "react";
import { type App, sectionItems } from "../apps";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import { resolvePrimaryHub } from "../primaryHub";
import { iconOf } from "../pages/icons";
import { shown } from "../pages/values";
import { usePath } from "../router";
import { usePersonalFavorites } from "./shellPreferences";

type Row = Record<string, unknown> & { id: string };

export function AppQuickHubsSection({
  app,
  tenantId,
  principalId,
  remoteFavorites,
}: {
  app: App;
  tenantId: string;
  principalId: string;
  remoteFavorites?: string;
}) {
  const currentPath = usePath();
  const types = useRead<Api.EntityInfo[]>("/v1/entities");
  const entities = types.status === "ready" ? types.data : [];

  const { items: favs } = usePersonalFavorites(tenantId, principalId, app.id, remoteFavorites);

  const menuLabels = useMemo(
    () => new Set(app.sections.flatMap(sectionItems).flatMap((entry) => [entry.label, t(entry.label)])),
    [app.sections],
  );

  const hubTarget = useMemo(() => resolvePrimaryHub(app, entities), [app, entities]);

  const hubRead = useRead<Api.RecordPage>(
    hubTarget ? `/v1/records/${hubTarget.entity.type}?limit=${hubTarget.limit + 1}` : null,
  );

  const hubRows =
    hubTarget && hubRead.status === "ready" && hubRead.data.total >= 1 && hubRead.data.total <= hubTarget.limit
      ? (hubRead.data.records as Row[])
      : [];

  if (favs.length === 0 && hubRows.length === 0) return null;

  return (
    <>
      {favs.length > 0 && (
        <>
          <Divider />
          <SideNavSection title={t("Favorites")}>
            <VStack gap={0.5}>
              {favs.map((fav) => (
                <SideNavItem
                  key={`${fav.type}:${fav.id}`}
                  size="sm"
                  label={fav.label}
                  icon={iconOf(fav.icon || "", StarIcon)}
                  href={fav.href}
                  isSelected={currentPath === fav.href || currentPath.startsWith(`${fav.href}/`)}
                />
              ))}
            </VStack>
          </SideNavSection>
        </>
      )}
      {hubTarget && hubRows.length > 0 && (
        <>
          <Divider />
          <SideNavSection title={t(hubTarget.entity.plural)}>
            <VStack gap={0.5}>
              {hubRows.map((row) => {
                const rawLabel = shown(row[hubTarget.entity.display]) || row.id;
                const label = menuLabels.has(rawLabel) ? `${rawLabel} · ${row.id}` : rawLabel;
                const rowHref = `${hubTarget.basePath}/${encodeURIComponent(row.id)}`;
                return (
                  <SideNavItem
                    key={row.id}
                    size="sm"
                    label={label}
                    icon={iconOf(String(row.icon || hubTarget.entity.icon || ""), FolderIcon)}
                    href={rowHref}
                    isSelected={currentPath === rowHref || currentPath.startsWith(`${rowHref}/`)}
                  />
                );
              })}
            </VStack>
          </SideNavSection>
        </>
      )}
    </>
  );
}
