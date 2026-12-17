import { Divider } from "@astryxdesign/core/Divider";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Heading, Text } from "@astryxdesign/core/Text";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import { CodeValue, PersonAvatar, ReferenceValue, SemanticValue } from "../semantic";
import { elementType, personStereotype } from "./enterprise";

function FacetDetail({ type, id, entity }: { type: string; id: string; entity: Api.EntityInfo }) {
  const read = useRead<Api.RecordView>(`/v1/records/${encodeURIComponent(type)}/${encodeURIComponent(id)}`);
  const values = read.status === "ready" ? read.data.values : undefined;
  const refs = read.status === "ready" ? read.data.refs : undefined;
  const fields = entity.fields.filter((field) => field.name !== "base" && values?.[field.name] != null && values[field.name] !== "");
  return (
    <VStack gap={2}>
      <Heading level={3} accessibilityLevel={3}>{t(entity.title)}</Heading>
      {read.status === "loading" && <Skeleton height={36} />}
      {values && (fields.length > 0 ? (
        <MetadataList>
          {fields.map((field) => (
            <MetadataListItem key={field.name} label={t(field.title)}>
              <SemanticValue field={field} value={values[field.name]} refs={refs?.[field.name]} size="sm" surface="detail" />
            </MetadataListItem>
          ))}
        </MetadataList>
      ) : (
        <Text type="supporting" color="secondary">{t("Nothing filled in yet.")}</Text>
      ))}
    </VStack>
  );
}

export function ElementExpandedBody({ id, fallbackName }: { id: string; fallbackName?: string }) {
  const modelRead = useRead<Api.EnterpriseModel>("/v1/enterprise");
  const resolved = useRead<Api.EnterpriseQueryResult>(`/v1/enterprise-resolve?ids=${encodeURIComponent(id)}`);
  const references = useRead<Api.EnterpriseReferenceGroup[]>(`/v1/enterprise-references?element=${encodeURIComponent(id)}`);
  const entities = useRead<Api.EntityInfo[]>("/v1/entities");

  if (modelRead.status === "loading" && resolved.status === "loading") {
    return (
      <VStack gap={2}>
        {[0, 1, 2].map((index) => <Skeleton key={index} height={28} index={index} />)}
      </VStack>
    );
  }

  const model = modelRead.status === "ready" ? modelRead.data : undefined;
  const fromResolve = resolved.status === "ready" ? resolved.data.elements.find((item) => item.id === id) : undefined;
  const fromModel = model?.elements.find((item) => item.id === id && !item.deleted);
  const name = fromResolve?.name || fromModel?.name || fallbackName || id;
  const kind = fromResolve?.kind || (fromModel as { kind?: string } | undefined)?.kind;
  const shortName = fromResolve?.shortName || (fromModel as { shortName?: string } | undefined)?.shortName;
  const closed = Boolean(fromResolve?.closed);
  const stereotype = fromModel?.stereotype;
  const nameOf = (targetId: string) => model?.elements.find((candidate) => candidate.id === targetId)?.name ?? targetId;
  const parents = (model?.relationships ?? [])
    .filter((rel) => rel.source === id && rel.target && rel.target !== id && rel.stereotype !== "SignsInAs")
    .map((rel) => ({ id: rel.target, name: nameOf(rel.target) }));
  const children = (model?.relationships ?? [])
    .filter((rel) => rel.target === id && rel.source && !rel.source.startsWith("member:") && rel.stereotype !== "SignsInAs")
    .slice(0, 24)
    .map((rel) => ({ id: rel.source, name: nameOf(rel.source) }));

  const groups = references.status === "ready" ? references.data : [];
  const described = entities.status === "ready" ? entities.data : [];
  const facetOf = (group: Api.EnterpriseReferenceGroup) => {
    const entity = described.find((candidate) => candidate.type === group.type);
    return entity?.extends === elementType && group.field === "base" ? entity : undefined;
  };
  const others = groups.filter((group) => !facetOf(group) && group.records.length > 0);

  return (
    <VStack gap={4}>
      <MetadataList>
        <MetadataListItem label={t("Name")}>{name}</MetadataListItem>
        {kind && <MetadataListItem label={t("Type")}>{t(kind)}</MetadataListItem>}
        {!kind && stereotype && <MetadataListItem label={t("Type")}>{t(stereotype === personStereotype ? "People" : "Organization element")}</MetadataListItem>}
        {shortName && <MetadataListItem label={t("Code")}>{shortName}</MetadataListItem>}
        <MetadataListItem label={t("Record ID")}><CodeValue value={id} size="xs" copyable /></MetadataListItem>
        {closed && <MetadataListItem label={t("State")}>{t("Closed")}</MetadataListItem>}
        {parents.length > 0 && (
          <MetadataListItem label={t("Parent unit")}>
            <HStack gap={2} wrap="wrap">
              {parents.map((unit) => <ReferenceValue key={unit.id} type={elementType} id={unit.id} name={unit.name} size="sm" />)}
            </HStack>
          </MetadataListItem>
        )}
        {children.length > 0 && (
          <MetadataListItem label={stereotype === personStereotype ? t("Units") : t("Sub-units")}>
            <HStack gap={2} wrap="wrap">
              {children.map((unit) => <ReferenceValue key={unit.id} type={elementType} id={unit.id} name={unit.name} size="sm" />)}
            </HStack>
          </MetadataListItem>
        )}
      </MetadataList>
      {groups.flatMap((group) => {
        const entity = facetOf(group);
        return entity ? group.records.map((record) => <FacetDetail key={`${record.type}/${record.id}`} type={record.type} id={record.id} entity={entity} />) : [];
      })}
      {others.length > 0 && (
        <>
          <Divider />
          <VStack gap={2}>
            <Heading level={3} accessibilityLevel={3}>{t("Named in")}</Heading>
            <MetadataList>
              {others.map((group) => (
                <MetadataListItem key={`${group.type}/${group.field}`} label={`${t(group.title)} · ${t(group.fieldTitle)}`}>
                  <HStack gap={2} wrap="wrap">
                    {group.records.map((record) => (
                      <ReferenceValue key={record.id} type={record.type} id={record.id} name={record.name || record.id} size="sm" />
                    ))}
                  </HStack>
                </MetadataListItem>
              ))}
            </MetadataList>
          </VStack>
        </>
      )}
    </VStack>
  );
}

export function MemberExpandedBody({ id, fallbackName }: { id: string; fallbackName?: string }) {
  const members = useRead<Api.MemberView[]>("/v1/members");
  const modelRead = useRead<Api.EnterpriseModel>("/v1/enterprise");
  const matched = members.status === "ready" ? members.data.find((entry) => entry.id === id) : undefined;
  const model = modelRead.status === "ready" ? modelRead.data : undefined;
  const directElement = model?.elements.find((item) => item.id === id && !item.deleted);
  const linkedPersonId = directElement?.id ?? model?.relationships.find((rel) => rel.stereotype === "SignsInAs" && rel.source === `member:${id}`)?.target;
  const displayName = matched?.profile.displayName || directElement?.name || fallbackName || id;
  const roles = matched
    ? Object.entries(matched.roles).filter(([, role]) => Boolean(role)).map(([app, role]) => `${app}: ${role}`).join(", ")
    : "";

  return (
    <VStack gap={4}>
      <HStack gap={3} vAlign="center">
        <PersonAvatar id={id} name={displayName} size="lg" />
        <VStack gap={0.5}>
          <Heading level={3} accessibilityLevel={3}>{displayName}</Heading>
          {matched?.profile.title && <Text type="supporting" color="secondary">{matched.profile.title}</Text>}
        </VStack>
      </HStack>
      <MetadataList>
        <MetadataListItem label={t("ID")}><CodeValue value={id} size="xs" copyable /></MetadataListItem>
        {matched?.profile.email && <MetadataListItem label={t("Email")}>{matched.profile.email}</MetadataListItem>}
        {matched?.profile.title && <MetadataListItem label={t("Job title")}>{matched.profile.title}</MetadataListItem>}
        {roles && <MetadataListItem label={t("Roles")}>{roles}</MetadataListItem>}
      </MetadataList>
      {linkedPersonId && (
        <>
          <Divider />
          <ElementExpandedBody id={linkedPersonId} fallbackName={displayName} />
        </>
      )}
    </VStack>
  );
}
