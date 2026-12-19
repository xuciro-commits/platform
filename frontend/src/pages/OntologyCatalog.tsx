import { Button } from "@astryxdesign/core/Button";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Heading, Text } from "@astryxdesign/core/Text";
import { useEffect, useMemo, useState } from "react";
import { usePageCommands } from "../commandScope";
import { type Api, type Read, useRead } from "../host";
import { t } from "../i18n";
import { navigate, usePath, useSearch } from "../router";
import { ActionDialog } from "./ActionDialog";
import { type ListColumn, type ListShape, ListView } from "./ListPage";
import {
  type CatalogProjectedRow,
  type CatalogScope,
  deriveInterfaces,
  deriveObjectTypeGroups,
  deriveRelationships,
  deriveSharedProperties,
  deriveValueTypes,
  enrichExplicitRow,
  PROJECTED_ONTOLOGY_KINDS,
} from "./ontologyProjection";
import { ObjectDefinitionPage } from "./ObjectDefinitionPage";
import { Records } from "./RecordList";

type Directory = { resources: Api.ResourceEntry[] };
type Declared = Parameters<typeof Records>[0]["declared"];
type Catalog = { kind: string; title: string; about: string; author?: Declared; instances?: boolean };
type Row = CatalogProjectedRow;

const refKey = (ref: Api.AssetRef) => JSON.stringify([ref.app, ref.kind, ref.name]);
const namespace = (ref: Api.AssetRef) => (ref.name.includes(".") ? ref.name.split(".")[0] : ref.app);
const options = (values: string[], translate = false) =>
  [...new Set(values.filter(Boolean))].sort().map((value) => ({ value, label: translate ? t(value) : value }));
const titleOf = (def?: Api.Definition) =>
  def?.entity?.title ??
  def?.action?.title ??
  def?.linkType?.title ??
  def?.interface?.title ??
  def?.propertyType?.title ??
  def?.valueType?.title ??
  def?.objectTypeGroup?.title;
const archived = (row: Api.ResourceEntry) => row.archived || row.state === "archived";

function catalogRows(
  resources: Api.ResourceEntry[],
  definitions: Api.Definition[],
  base: string,
  kind: string,
  includeObjects: boolean,
  author?: Declared,
): Row[] {
  const registered = new Map(resources.map((row) => [refKey(row.ref), row]));
  const published = new Map(definitions.map((def) => [refKey(def.ref), def]));
  const projectNames = new Map(resources.filter((row) => row.ref.kind === "app" && row.draft).map((row) => [row.draft, row.title]));
  const matchesKind = (ref: Api.AssetRef) => ref.kind === kind || (includeObjects && ref.kind === "object");
  const keys = new Set([
    ...resources.filter((row) => matchesKind(row.ref)).map((row) => refKey(row.ref)),
    ...definitions.filter((def) => matchesKind(def.ref)).map((def) => refKey(def.ref)),
  ]);
  return [...keys].flatMap((key) => {
    const resource = registered.get(key);
    const def = resource && !resource.canOpen ? undefined : published.get(key);
    if (resource && archived(resource)) return [];
    if (!resource && !def) return [];
    const ref = resource?.ref ?? def!.ref;
    const target = def?.action?.target;
    const parent = target ? registered.get(refKey({ app: ref.app, kind: "object", name: target })) : undefined;
    const generated = Boolean(def && def.source !== "code" && parent && (!resource || (resource.managedBy === "platform" && !resource.draft)));
    const owner = generated ? parent : resource;
    const managedBy = owner?.managedBy ?? def?.managedBy ?? "";
    const source =
      def?.source === "code" || (managedBy === "platform" && !generated)
        ? "Platform definition"
        : managedBy && managedBy !== "platform"
          ? "Package definition"
          : "Workspace definition";
    const project = owner?.project ?? def?.owningProject ?? "";
    const open = resource?.canOpen ?? Boolean(def);
    const href = open && author && resource?.type === author.type && resource.draft ? `${base}/${encodeURIComponent(resource.draft)}` : undefined;
    return [
      {
        id: key,
        ref,
        title: titleOf(def) || resource?.title || ref.name,
        namespace: namespace(ref),
        project: projectNames.get(project) ?? project,
        source,
        package: source === "Package definition" ? managedBy : "",
        state: resource?.state ?? (def ? "published" : ""),
        version: resource ? String(resource.version) : (def?.version ?? ""),
        updated: resource?.changed?.at ?? "",
        href,
        definition: def,
        canOpen: open,
        access: !open ? "Discover only" : resource?.canEdit && href ? "Editable definition" : "Read-only definition",
        target: target ?? def?.linkType?.parent.name,
        sourceObject: def?.linkType?.child.name,
        field: def?.linkType?.via,
        inverse: def?.linkType?.reverse,
        relationKind: ref.kind === "link-type" ? "Link type" : undefined,
      },
    ];
  });
}

function CatalogList({
  catalog,
  base,
  scope,
  derivedView,
  wantsCreate,
  changeScope,
  changeView,
}: {
  catalog: Catalog;
  base: string;
  scope: CatalogScope;
  derivedView: boolean;
  wantsCreate: boolean;
  changeScope: (scope: CatalogScope) => void;
  changeView: (mode: string) => void;
}) {
  const currentSearch = useSearch();
  const needsObjects = PROJECTED_ONTOLOGY_KINDS.has(catalog.kind);
  const needsApps = catalog.kind === "object-type-group" && derivedView;
  const directory = useRead<Directory>("/v1/resources");
  const definitions = useRead<Api.Definition[]>(`/v1/definitions?kind=${encodeURIComponent(catalog.kind)}`);
  const objectDefinitions = useRead<Api.Definition[]>(needsObjects ? "/v1/definitions?kind=object" : null);
  const appViews = useRead<Api.ApplicationView[]>(needsApps ? "/v1/applications" : null);
  const actions = useRead<Api.Action[]>(catalog.author ? "/v1/actions" : null);
  const entities = useRead<Api.EntityInfo[]>(catalog.author && !catalog.author.creator ? "/v1/entities" : null);
  const [creating, setCreating] = useState<Record<string, unknown> | false>(false);
  const createAction = actions.status === "ready" && catalog.author ? actions.data.find((action) => action.schema === `${catalog.author!.type}.create`) : undefined;
  const authorEntity = entities.status === "ready" && catalog.author ? entities.data.find((entity) => entity.type === catalog.author!.type) : undefined;
  const canCreate = Boolean(createAction && catalog.author && (catalog.author.creator || authorEntity));

  useEffect(() => {
    if (!wantsCreate || !canCreate) return;
    setCreating({});
    const next = new URLSearchParams(currentSearch);
    next.delete("create");
    if (next.get("mode") === "create") next.delete("mode");
    void navigate(base + (next.size ? `?${next}` : ""), history.state, true);
  }, [wantsCreate, canCreate, currentSearch, base]);

  usePageCommands(canCreate && createAction ? [{ id: `create:${catalog.kind}`, label: t(createAction.title || "New"), run: () => setCreating({}) }] : []);

  const read: Read<Row[]> = useMemo(() => {
    if (directory.status !== "ready") return directory;
    if (definitions.status !== "ready") return definitions;
    if (needsObjects && objectDefinitions.status !== "ready") return objectDefinitions;
    if (needsApps && appViews.status !== "ready") return appViews;
    const objDefs = needsObjects && objectDefinitions.status === "ready" ? objectDefinitions.data : [];
    const includeRelObjects = catalog.kind === "link-type" && derivedView;
    const baseRows = catalogRows(
      directory.data.resources,
      includeRelObjects ? definitions.data.concat(objDefs) : definitions.data,
      base,
      catalog.kind,
      includeRelObjects,
      catalog.author,
    );
    const explicit = baseRows
      .filter((row) => row.ref.kind === catalog.kind)
      .map((row) => (needsObjects ? enrichExplicitRow(row, objDefs, t) : row));
    const scopedExplicit = explicit.filter(
      (row) => (scope === "all" || (scope === "platform") === (row.source === "Platform definition")) && (!catalog.instances || row.definition?.entity),
    );
    if (!derivedView) return { status: "ready", data: scopedExplicit };
    let projected: Row[] = [];
    if (catalog.kind === "link-type") {
      projected = deriveRelationships(baseRows).filter(
        (row) => scope === "all" || (scope === "platform") === (row.source === "Platform definition"),
      );
    } else if (catalog.kind === "interface") {
      projected = deriveInterfaces(explicit, objDefs, scope, t);
    } else if (catalog.kind === "property-type") {
      projected = deriveSharedProperties(explicit, objDefs, scope, t);
    } else if (catalog.kind === "value-type") {
      projected = deriveValueTypes(explicit, objDefs, scope, t);
    } else if (catalog.kind === "object-type-group") {
      projected = deriveObjectTypeGroups(explicit, objDefs, appViews.status === "ready" ? appViews.data : [], scope, t);
    }
    return { status: "ready", data: [...scopedExplicit, ...projected] };
  }, [directory, definitions, needsObjects, objectDefinitions, needsApps, appViews, base, catalog, derivedView, scope]);

  const shape = useMemo<ListShape<Row[], Row>>(() => {
    const rows = read.status === "ready" ? read.data : [];
    const byId = new Map(rows.map((r) => [r.id, r]));
    const column = (key: keyof Row, header: string, translate = false): ListColumn<Row> => ({
      key: String(key),
      header,
      text: (row) => (translate ? t(String(row[key] ?? "")) : String(row[key] ?? "")),
      value: (row) => String(row[key] ?? ""),
      options: options(rows.map((row) => String(row[key] ?? "")), translate),
    });
    const columns: ListColumn<Row>[] = [
      {
        key: "title",
        header: catalog.author?.type === "build.object" ? "Label" : "Name",
        text: (row) => t(catalog.instances ? row.definition?.entity?.plural || row.title : row.title),
      },
      { key: "name", header: "API name", text: (row) => row.ref.name, kind: "code" },
      column("namespace", "Namespace"),
      column("project", "Project"),
      column("source", "Source", true),
      { key: "owner", header: "Owner", text: (row) => row.ref.app, options: options(rows.map((row) => row.ref.app)) },
      { ...column("package", "Package"), hiddenByDefault: true },
      { ...column("access", "Access", true), hiddenByDefault: true },
    ];
    if (catalog.kind === "action" || catalog.kind === "link-type") {
      columns.splice(2, 0, { key: "target", header: "Target", text: (row) => row.target ?? "" });
    }
    if (catalog.kind === "link-type") {
      columns.splice(
        2,
        0,
        {
          key: "relationKind",
          header: "Type",
          text: (row) => t(row.relationKind ?? ""),
          options: options(rows.map((row) => row.relationKind ?? ""), true),
          value: (row) => row.relationKind ?? "",
        },
        { key: "sourceObject", header: "Source object", text: (row) => row.sourceObject ?? "" },
        { key: "field", header: "Reference field", text: (row) => row.field ?? "" },
        { key: "inverse", header: "Inverse", text: (row) => row.inverse ?? "" },
      );
    }
    if (catalog.kind === "interface") {
      columns.splice(
        2,
        0,
        { key: "fieldSignature", header: "Field signature", kind: "code", text: (row) => row.fieldSignature ?? "" },
        {
          key: "objectCount",
          header: "Implementations",
          kind: "number",
          integer: true,
          text: (row) => (row.objectCount != null ? String(row.objectCount) : ""),
          value: (row) => row.objectCount,
        },
      );
    }
    if (catalog.kind === "property-type") {
      columns.splice(
        2,
        0,
        {
          key: "dataType",
          header: "Data type",
          kind: "code",
          text: (row) => row.dataType ?? "",
          options: options(rows.map((row) => row.dataType ?? "")),
          value: (row) => row.dataType ?? "",
        },
        {
          key: "objectCount",
          header: "Object count",
          kind: "number",
          integer: true,
          text: (row) => (row.objectCount != null ? String(row.objectCount) : ""),
          value: (row) => row.objectCount,
        },
      );
    }
    if (catalog.kind === "value-type") {
      columns.splice(
        2,
        0,
        {
          key: "baseType",
          header: "Base type",
          kind: "code",
          text: (row) => row.baseType ?? "",
          options: options(rows.map((row) => row.baseType ?? "")),
          value: (row) => row.baseType ?? "",
        },
        { key: "constraint", header: "Constraint", text: (row) => row.constraint ?? "" },
        {
          key: "objectCount",
          header: "Object count",
          kind: "number",
          integer: true,
          text: (row) => (row.objectCount != null ? String(row.objectCount) : ""),
          value: (row) => row.objectCount,
        },
      );
    }
    if (catalog.kind === "object-type-group") {
      columns.splice(
        4,
        0,
        {
          key: "objectCount",
          header: "Members",
          kind: "number",
          integer: true,
          text: (row) => (row.objectCount != null ? String(row.objectCount) : ""),
          value: (row) => row.objectCount,
        },
        { key: "memberSummary", header: "Member objects", text: (row) => row.memberSummary ?? "" },
      );
    }
    if (catalog.kind === "object") {
      columns.push({
        key: "properties",
        header: "Properties",
        kind: "number",
        text: (row) => (row.definition?.entity ? String(row.definition.entity.fields.length) : ""),
        value: (row) => row.definition?.entity?.fields.length,
      });
    }
    if (!catalog.instances) {
      columns.push(
        {
          ...column("state", "State", true),
          dot: (row) => (row.state === "active" || row.state === "published" ? "success" : row.state === "draft" ? "warning" : undefined),
        },
        { key: "version", header: "Version", text: (row) => row.version },
        { key: "updated", header: "Updated", kind: "time", text: (row) => row.updated },
      );
    }
    const detail = PROJECTED_ONTOLOGY_KINDS.has(catalog.kind)
      ? (chosenId: string) => {
          const row = byId.get(chosenId);
          if (!row) return null;
          const related = row.relatedObjects ?? [];
          const sectionTitle =
            catalog.kind === "interface"
              ? t("Implementing objects")
              : catalog.kind === "object-type-group"
                ? t("Member objects")
                : t("Shared objects");
          return (
            <VStack gap={3}>
              {row.description && (
                <Text type="supporting" color="secondary">
                  {t(row.description)}
                </Text>
              )}
              {!row.href && canCreate && row.promoteInitial && (
                <HStack>
                  <Button
                    size="sm"
                    variant="primary"
                    label={t("Promote to definition")}
                    onClick={() => setCreating(row.promoteInitial!)}
                  />
                </HStack>
              )}
              {related.length > 0 && (
                <VStack gap={2}>
                  <Heading level={4} accessibilityLevel={3}>
                    {`${sectionTitle} (${related.length})`}
                  </Heading>
                  <HStack gap={1.5} wrap="wrap">
                    {related.slice(0, 24).map((member) => (
                      <Button
                        key={member.type}
                        size="sm"
                        variant="secondary"
                        label={t(member.title)}
                        href={`/ontology/object-types/${encodeURIComponent(member.type)}`}
                      />
                    ))}
                  </HStack>
                </VStack>
              )}
            </VStack>
          );
        }
      : undefined;
    return {
      title: catalog.title,
      about: catalog.about,
      detail,
      rows: (answer) => answer,
      id: (row) => row.id,
      link: (row) =>
        catalog.instances
          ? `${base}/${encodeURIComponent(row.ref.name)}`
          : (row.href ?? (catalog.kind === "object" ? `${base}/${encodeURIComponent(row.ref.name)}` : "")),
      columns,
      groups: [
        { key: "namespace", label: "Namespace", of: (row) => row.namespace },
        { key: "project", label: "Project", of: (row) => row.project },
        { key: "source", label: "Source", of: (row) => t(row.source) },
        { key: "owner", label: "Owner", of: (row) => row.ref.app },
        ...(!catalog.instances ? [{ key: "state", label: "State", of: (row: Row) => t(row.state) }] : []),
        ...(catalog.kind === "link-type"
          ? [
              { key: "relationKind", label: "Type", of: (row: Row) => t(row.relationKind ?? "") },
              { key: "sourceObject", label: "Source object", of: (row: Row) => row.sourceObject ?? "" },
            ]
          : []),
        ...(catalog.kind === "property-type" ? [{ key: "dataType", label: "Data type", of: (row: Row) => row.dataType ?? "" }] : []),
        ...(catalog.kind === "value-type" ? [{ key: "baseType", label: "Base type", of: (row: Row) => row.baseType ?? "" }] : []),
        ...(catalog.kind === "action" || catalog.kind === "link-type" ? [{ key: "target", label: "Target", of: (row: Row) => row.target ?? "" }] : []),
      ],
    };
  }, [read, catalog, base, canCreate]);

  const supportsProjection = PROJECTED_ONTOLOGY_KINDS.has(catalog.kind);
  const toggleLabel =
    catalog.kind === "link-type"
      ? t(derivedView ? "Link type definitions" : "Object relationships")
      : t(derivedView ? "Explicit definitions" : "Live projection");
  const toggleNextMode = catalog.kind === "link-type" ? (derivedView ? "links" : "") : derivedView ? "explicit" : "";

  return (
    <>
      <ListView
        definition={shape}
        read={read}
        primary={
          <HStack gap={2} vAlign="center" wrap="wrap">
            <SegmentedControl size="sm" label={t("Resource scope")} value={scope} onChange={(value) => changeScope(value as CatalogScope)}>
              <SegmentedControlItem value="business" label={t("Business resources")} />
              <SegmentedControlItem value="platform" label={t("Platform resources")} />
              <SegmentedControlItem value="all" label={t("All resources")} />
            </SegmentedControl>
            {supportsProjection && <Button label={toggleLabel} variant="secondary" onClick={() => changeView(toggleNextMode)} />}
            {catalog.author && <Button label={t("Manage definitions")} variant="secondary" onClick={() => changeView("authoring")} />}
            {canCreate && <Button label={t("New")} variant="primary" onClick={() => setCreating({})} />}
          </HStack>
        }
      />
      {creating && createAction && catalog.author?.creator && (
        <catalog.author.creator
          onClose={() => setCreating(false)}
          onDone={(created) => {
            setCreating(false);
            void navigate(`${base}/${encodeURIComponent(created)}`, { fresh: created });
          }}
        />
      )}
      {creating && createAction && catalog.author && !catalog.author.creator && authorEntity && (
        <ActionDialog
          action={createAction}
          described={authorEntity}
          heading={t(createAction.title)}
          confirm={t("Create")}
          revision={0}
          initial={creating}
          owned={catalog.author.project}
          onClose={() => setCreating(false)}
          quick={Object.keys(creating).length === 0}
          onDone={(created) => {
            setCreating(false);
            void navigate(`${base}/${encodeURIComponent(created)}`, { fresh: created });
          }}
        />
      )}
    </>
  );
}

function ObjectDetailOrAuthorRoute({
  author,
  base,
  rawId,
  onCatalog,
}: {
  author: Declared;
  base: string;
  rawId: string;
  onCatalog: () => void;
}) {
  const directory = useRead<Directory>("/v1/resources");
  const decodedId = decodeURIComponent(rawId);
  const fresh = (history.state as { fresh?: string } | null)?.fresh;
  if (fresh !== decodedId && directory.status === "loading") return null;
  const isDraft =
    fresh === decodedId ||
    (directory.status === "ready" && directory.data.resources.some((r) => r.type === author.type && r.draft === decodedId));
  if (isDraft) {
    return (
      <Records
        declared={author}
        listPath={base}
        id={rawId}
        primaryExtra={<Button label={t("Resource catalog")} variant="secondary" onClick={onCatalog} />}
      />
    );
  }
  return <ObjectDefinitionPage typeName={decodedId} backHref={base} />;
}

export function ontologyCatalog(catalog: Catalog) {
  return Object.assign(
    function CatalogEntry() {
      const [, app, entry, id] = usePath().split("/");
      const base = `/${app}/${entry}`;
      const params = new URLSearchParams(useSearch());
      const mode = params.get("mode");
      const wantsCreate = mode === "create" || params.get("create") === "1";
      const scope: CatalogScope = params.get("scope") === "platform" ? "platform" : params.get("scope") === "all" ? "all" : "business";
      const changeScope = (next: CatalogScope) => {
        params.set("scope", next);
        navigate(`${base}?${params}`);
      };
      const changeView = (next: string) => {
        const query = new URLSearchParams({ scope });
        if (next) query.set("mode", next);
        navigate(`${base}?${query}`);
      };
      if (catalog.kind === "object" && !catalog.instances && catalog.author && id && mode !== "authoring" && params.get("definitions") !== "1") {
        return <ObjectDetailOrAuthorRoute author={catalog.author} base={base} rawId={id} onCatalog={() => changeView("")} />;
      }
      if (catalog.author && (id || mode === "authoring" || params.get("definitions") === "1")) {
        return (
          <Records
            declared={catalog.author}
            listPath={base}
            id={id}
            primaryExtra={<Button label={t("Resource catalog")} variant="secondary" onClick={() => changeView("")} />}
          />
        );
      }
      const derivedView =
        PROJECTED_ONTOLOGY_KINDS.has(catalog.kind) && mode !== "links" && mode !== "explicit";
      return (
        <CatalogList
          catalog={catalog}
          base={base}
          scope={scope}
          derivedView={derivedView}
          wantsCreate={wantsCreate}
          changeScope={changeScope}
          changeView={changeView}
        />
      );
    },
    { recordType: catalog.author?.type },
  );
}
