import { Button } from "@astryxdesign/core/Button";
import { installedApps, masterDataCenter, pathOf, sectionItems, settingsHref } from "../apps";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import { ListView } from "./ListPage";

type Entry = { id: string; title: string; set: string; about: string; href: string };

const entries = (views: Api.ApplicationView[]): Entry[] => {
  const center = masterDataCenter(installedApps(views, []));
  return center.sections.slice(1).flatMap((section) => sectionItems(section).flatMap((entry) => {
    const href = pathOf(center, entry);
    return (entry.settings ?? [{ type: entry.id, label: entry.label, description: entry.description }]).map((item) => ({
      id: `${entry.id}:${item.type}`, title: item.label, set: section.title, about: item.description ?? "",
      href: entry.settings ? settingsHref(href, item.type) : href,
    }));
  }));
};

export function MasterData() {
  const read = useRead<Api.ApplicationView[]>("/v1/applications");
  const me = useRead<Api.MeView>("/v1/me");
  const canManage = me.status === "ready" && me.data.apps.some((entry) => entry.id === "platform");
  return (
    <ListView
      read={read}
      definition={{
        title: "Master data",
        about: "Shared records from the master data available in this workspace.",
        rows: entries,
        id: (entry) => entry.id,
        link: (entry) => entry.href,
        emptyActions: canManage ? <Button label={t("Browse marketplace")} variant="primary" href="/delivery/marketplace?kind=master-data" /> : undefined,
        groups: [{ key: "set", label: "Category", of: (entry) => entry.set }],
        columns: [
          { key: "title", header: "Name", text: (entry) => entry.title },
          { key: "set", header: "Category", text: (entry) => entry.set },
          { key: "about", header: "Description", text: (entry) => entry.about },
        ],
      }}
    />
  );
}
