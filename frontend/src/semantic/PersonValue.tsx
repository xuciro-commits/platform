import { Avatar } from "@astryxdesign/core/Avatar";
import { AvatarGroup, AvatarGroupOverflow } from "@astryxdesign/core/AvatarGroup";
import { HoverCard } from "@astryxdesign/core/HoverCard";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import type { MarkdownInlinePlugin } from "@astryxdesign/core/Markdown";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Heading, Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { ArrowsPointingOutIcon } from "@heroicons/react/24/outline";
import { type ComponentProps, type SyntheticEvent, useEffect, useMemo, useRef, useState } from "react";
import { type Api, readSnapshot, useRead } from "../host";
import { t } from "../i18n";
import { defaultAvatarFor, useAvatarDirectory, useAvatarUrl } from "../pages/avatars";
import { usePeek } from "../peekScope";
import { avatarSizeOf, type SemanticSize, textTypeOf } from "./types";

type AvatarPropSize = ComponentProps<typeof Avatar>["size"];

export type PersonItem = {
  id?: string;
  name?: string;
  avatar?: string;
  agent?: boolean;
};

type DirectoryPerson = {
  id: string;
  name: string;
  avatar?: string;
  unit?: string;
  agent?: boolean;
};

export function isAgentIdentity(id?: string, explicit?: boolean): boolean {
  if (explicit != null) return explicit;
  if (!id) return false;
  return (
    id === "assistant" ||
    id.startsWith("agent:") ||
    id.startsWith("agent-") ||
    id.startsWith("bot-") ||
    id.startsWith("app:")
  );
}

export function resolveBuiltinIdentityName(id?: string): string | undefined {
  if (!id) return undefined;
  if (id === "assistant" || id === "app:ai" || id === "app:agent") return t("Assistant");
  if (id === "app:automate") return t("Automation");
  if (id === "app:monitoring") return t("Monitoring");
  return undefined;
}

type Directory = { resolve: (id?: string, name?: string) => DirectoryPerson | undefined };
type EnterpriseDirectory = Pick<Api.EnterpriseModel, "elements" | "relationships">;
const emptyMembers: Api.MemberOption[] = [];
const emptyEnterprise: EnterpriseDirectory = { elements: [], relationships: [] };
const directories = new WeakMap<Api.MemberOption[], WeakMap<EnterpriseDirectory, Directory>>();

function buildDirectory(members: Api.MemberOption[], enterprise: EnterpriseDirectory): Directory {
  const byId = new Map<string, DirectoryPerson>();
  const byName = new Map<string, DirectoryPerson>();
  if (enterprise) {
    const elements = enterprise.elements as (Api.EnterpriseModel["elements"][number] & { avatar?: string })[];
    const unitNames = new Map<string, string>();
    for (const element of elements) {
      if (element.stereotype === "ActualOrganization" && !element.deleted) {
        unitNames.set(element.id, element.name);
      }
    }
    const personUnit = new Map<string, string>();
    for (const rel of enterprise.relationships) {
      if (rel.source && rel.target && unitNames.has(rel.target) && !personUnit.has(rel.source)) {
        personUnit.set(rel.source, unitNames.get(rel.target)!);
      }
    }
    for (const element of elements) {
      if (element.stereotype !== "ActualPerson" || element.deleted) continue;
      const entry: DirectoryPerson = {
        id: element.id,
        name: element.name || element.id,
        avatar: element.avatar || defaultAvatarFor(element.id),
        unit: personUnit.get(element.id),
        agent: isAgentIdentity(element.id),
      };
      byId.set(entry.id, entry);
      if (entry.name && !byName.has(entry.name)) byName.set(entry.name, entry);
    }
  }
  if (members) {
    for (const member of members) {
      const existing = byId.get(member.id);
      const entry: DirectoryPerson = {
        id: member.id,
        name: member.name || existing?.name || member.id,
        avatar: member.avatar || existing?.avatar || defaultAvatarFor(member.id),
        unit: existing?.unit,
        agent: isAgentIdentity(member.id, existing?.agent),
      };
      byId.set(entry.id, entry);
      if (entry.name) byName.set(entry.name, entry);
    }
  }
  return {
    resolve: (id?: string, name?: string): DirectoryPerson | undefined =>
      (id ? byId.get(id) : undefined) ?? (name ? byName.get(name) : undefined),
  };
}

function directoryOf(members = emptyMembers, enterprise: EnterpriseDirectory = emptyEnterprise): Directory {
  let byEnterprise = directories.get(members);
  if (!byEnterprise) {
    byEnterprise = new WeakMap();
    directories.set(members, byEnterprise);
  }
  let directory = byEnterprise.get(enterprise);
  if (!directory) {
    directory = buildDirectory(members, enterprise);
    byEnterprise.set(enterprise, directory);
  }
  return directory;
}

export function personName(id: string): string | undefined {
  return (
    resolveBuiltinIdentityName(id) ??
    directoryOf(
      readSnapshot<Api.MemberOption[]>("/v1/member-directory"),
      readSnapshot<Api.EnterpriseModel>("/v1/enterprise"),
    ).resolve(id)?.name
  );
}

export function usePersonDirectory() {
  const members = useRead<Api.MemberOption[]>("/v1/member-directory");
  const enterprise = useRead<Api.EnterpriseModel>("/v1/enterprise");
  return directoryOf(members.status === "ready" ? members.data : undefined, enterprise.status === "ready" ? enterprise.data : undefined);
}

function toAvatarSize(size?: SemanticSize | AvatarPropSize): AvatarPropSize {
  if (!size) return "sm";
  if (size === "xs") return "xsm";
  if (size === "sm" || size === "md" || size === "lg") return avatarSizeOf(size);
  return size;
}

export function PersonAvatar({
  name,
  id,
  avatar,
  agent,
  size = "sm",
  tooltip = false,
}: {
  name: string;
  id?: string;
  avatar?: string;
  agent?: boolean;
  size?: SemanticSize | AvatarPropSize;
  tooltip?: boolean | string;
}) {
  const directory = useAvatarDirectory();
  const resolved = avatar ?? directory.of(id, name);
  return <ResolvedPersonAvatar name={name} id={id} avatar={resolved} agent={isAgentIdentity(id, agent)} size={size} tooltip={tooltip} />;
}

export function ResolvedPersonAvatar({ name, id, avatar, agent, size = "sm", tooltip = false }: {
  name: string; id?: string; avatar?: string; agent?: boolean; size?: SemanticSize | AvatarPropSize; tooltip?: boolean | string;
}) {
  const src = useAvatarUrl(avatar, id || name);
  const isAgent = isAgentIdentity(id, agent);
  return <Avatar name={name} src={src} size={toAvatarSize(size)} shape={isAgent ? "rounded" : "circle"} tooltip={tooltip} aria-hidden={!tooltip} />;
}

export function EntityAvatar({
  name,
  src,
  size = "sm",
  shape = "rounded",
  tooltip = false,
}: {
  name: string;
  src?: string;
  size?: SemanticSize | AvatarPropSize;
  shape?: "rounded" | "square";
  tooltip?: boolean | string;
}) {
  return <Avatar name={name} src={src} size={toAvatarSize(size)} shape={shape} tooltip={tooltip} aria-hidden={!tooltip} />;
}

function stopPersonEvent(event: SyntheticEvent) {
  event.stopPropagation();
}

function PersonCardContent({
  id,
  name,
  avatar,
  unit,
  agent,
  onExpand,
}: {
  id?: string;
  name: string;
  avatar?: string;
  unit?: string;
  agent?: boolean;
  onExpand?: () => void;
}) {
  const members = useRead<Api.MemberView[]>(id ? "/v1/members" : null);
  const matched = members.status === "ready" ? members.data.find((entry) => entry.id === id) : undefined;
  const email = matched?.profile.email;
  const jobTitle = matched?.profile.title;
  const isAgent = isAgentIdentity(id, agent ?? matched?.agent);
  const roleSummary = matched
    ? Object.entries(matched.roles)
        .filter(([, role]) => Boolean(role))
        .slice(0, 3)
        .map(([app, role]) => `${app}: ${role}`)
        .join(", ")
    : "";
  return (
    <VStack gap={2}>
      <HStack gap={2} vAlign="start">
        <PersonAvatar name={name} id={id} avatar={avatar} agent={isAgent} size="lg" tooltip={false} />
        <StackItem size="fill">
          <VStack gap={0.5}>
            <HStack gap={1.5} vAlign="center">
              <Heading level={4} maxLines={1}>{name}</Heading>
              {isAgent && <Token size="sm" color="purple" label={t("AI")} />}
            </HStack>
            {jobTitle && <Text type="supporting" color="secondary">{jobTitle}</Text>}
            {!jobTitle && id && id !== name && <Text type="code" color="secondary">{id}</Text>}
          </VStack>
        </StackItem>
        {onExpand && !isAgent && id && (
          <IconButton
            variant="ghost"
            size="sm"
            icon={<Icon icon={ArrowsPointingOutIcon} size="sm" />}
            label={t("Expand details")}
            tooltip={t("Expand details")}
            onClick={onExpand}
          />
        )}
      </HStack>
      {(email || unit || roleSummary) && (
        <MetadataList>
          {unit && <MetadataListItem label={t("Organization")}>{unit}</MetadataListItem>}
          {email && <MetadataListItem label={t("Email")}>{email}</MetadataListItem>}
          {roleSummary && <MetadataListItem label={t("Roles")}>{roleSummary}</MetadataListItem>}
        </MetadataList>
      )}
    </VStack>
  );
}

export function PersonValue({
  id,
  name,
  avatar,
  agent,
  variant = "avatar-name",
  size = "sm",
  color,
  weight,
  card = true,
}: {
  id?: string;
  name?: string;
  avatar?: string;
  agent?: boolean;
  variant?: "avatar-name" | "avatar-only";
  size?: SemanticSize | "xsm";
  color?: "primary" | "secondary";
  weight?: "normal" | "medium" | "semibold";
  card?: boolean;
}) {
  const peek = usePeek();
  const [open, setOpen] = useState(false);
  const [expanding, setExpanding] = useState(false);
  const [restored, setRestored] = useState(false);
  const cardRef = useRef<HTMLElement>(null);
  const directory = usePersonDirectory();
  const normalizedSize: SemanticSize = size === "xsm" ? "xs" : size;
  const resolved = directory.resolve(id, name);
  const builtinName = resolveBuiltinIdentityName(id);
  const fallbackUnknown = t("Unnamed member");
  const effectiveName =
    (name && name !== fallbackUnknown && name !== id ? name : undefined) ??
    resolved?.name ??
    builtinName ??
    (name && name !== fallbackUnknown ? name : undefined) ??
    id ??
    fallbackUnknown;
  const effectiveId = id ?? resolved?.id;
  const effectiveAvatar = avatar ?? resolved?.avatar;
  const isAgent = isAgentIdentity(effectiveId, agent ?? resolved?.agent);

  useEffect(() => {
    if (!restored) return;
    const onPointerDown = (event: PointerEvent) => {
      if (event.target instanceof Node && cardRef.current?.contains(event.target)) return;
      setRestored(false);
    };
    document.addEventListener("pointerdown", onPointerDown, true);
    return () => document.removeEventListener("pointerdown", onPointerDown, true);
  }, [restored]);

  const trigger = variant === "avatar-only" ? (
    <PersonAvatar
      name={effectiveName}
      id={effectiveId}
      avatar={effectiveAvatar}
      agent={isAgent}
      size={normalizedSize}
      tooltip={card ? false : effectiveName}
    />
  ) : (
    <HStack gap={normalizedSize === "xs" ? 1 : 2} vAlign="center">
      <PersonAvatar
        name={effectiveName}
        id={effectiveId}
        avatar={effectiveAvatar}
        agent={isAgent}
        size={normalizedSize}
        tooltip={false}
      />
      <Text
        type={textTypeOf(normalizedSize)}
        color={color}
        weight={weight ?? (normalizedSize === "lg" ? "semibold" : undefined)}
        maxLines={1}
      >
        {effectiveName}
      </Text>
      {isAgent && <Token size="sm" color="purple" label={t("AI")} />}
    </HStack>
  );

  if (!card) return trigger;

  const controlledOpen = expanding ? false : restored ? true : undefined;
  const shown = open || restored;

  return (
    <HoverCard
      isOpen={controlledOpen}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) setRestored(false);
      }}
      placement="below"
      alignment="start"
      content={
        shown ? (
          <VStack
            ref={cardRef}
            onClick={stopPersonEvent}
            onPointerDown={stopPersonEvent}
            onMouseUp={stopPersonEvent}
            onMouseLeave={() => {
              if (restored) setRestored(false);
            }}
          >
            <PersonCardContent
              id={effectiveId}
              name={effectiveName}
              avatar={effectiveAvatar}
              unit={resolved?.unit}
              agent={isAgent}
              onExpand={peek && effectiveId && !isAgent ? () => {
                setExpanding(true);
                setRestored(false);
                peek.expand({
                  type: "member",
                  id: effectiveId,
                  name: effectiveName,
                  onCollapse: () => {
                    setExpanding(false);
                    setRestored(true);
                  },
                  onDismiss: () => {
                    setExpanding(false);
                    setRestored(false);
                  },
                });
              } : undefined}
            />
          </VStack>
        ) : null
      }
    >
      {trigger}
    </HoverCard>
  );
}

export function PersonLabel(props: {
  name: string;
  id?: string;
  avatar?: string;
  agent?: boolean;
  size?: "xsm" | SemanticSize;
  color?: "primary" | "secondary";
  weight?: "normal" | "medium" | "semibold";
  card?: boolean;
}) {
  return <PersonValue {...props} variant="avatar-name" />;
}

export function MemberLabel(props: {
  name: string;
  id?: string;
  avatar?: string;
  size?: "xsm" | SemanticSize;
  color?: "primary" | "secondary";
  weight?: "normal" | "medium" | "semibold";
  card?: boolean;
}) {
  return <PersonValue {...props} variant="avatar-name" />;
}

export function PersonStack({
  items,
  names,
  max = 3,
  size = "xs",
}: {
  items?: PersonItem[];
  names?: string[];
  max?: number;
  size?: SemanticSize | "xsm";
}) {
  const directory = usePersonDirectory();
  const avatarDir = useAvatarDirectory();
  const normalizedSize: SemanticSize = size === "xsm" ? "xs" : size;
  const list: PersonItem[] = items ?? (names ?? []).map((entry) => ({ name: entry }));
  const resolved = list
    .map((entry) => {
      const found = directory.resolve(entry.id, entry.name);
      const label = entry.name || found?.name || resolveBuiltinIdentityName(entry.id) || entry.id || "";
      if (!label) return undefined;
      return {
        id: entry.id ?? found?.id,
        name: label,
        avatar: entry.avatar ?? found?.avatar ?? avatarDir.of(entry.id ?? found?.id, label),
      };
    })
    .filter((entry): entry is NonNullable<typeof entry> => Boolean(entry));

  if (resolved.length === 0) return null;
  const visibleLimit = resolved.length <= max + 1 ? resolved.length : max;
  const shown = resolved.slice(0, visibleLimit);
  const hidden = resolved.slice(visibleLimit);

  const group = (
    <AvatarGroup size={avatarSizeOf(normalizedSize)}>
      {shown.map((person, index) => (
        <GroupFace key={`${person.id ?? person.name}-${index}`} name={person.name} id={person.id} avatar={person.avatar} />
      ))}
      {hidden.length > 0 && <AvatarGroupOverflow count={hidden.length} />}
    </AvatarGroup>
  );

  if (hidden.length === 0) return group;

  return (
    <HoverCard
      placement="below"
      content={
        <VStack gap={1.5}>
          {resolved.map((person, index) => (
            <PersonValue
              key={`${person.id ?? person.name}-${index}`}
              id={person.id}
              name={person.name}
              avatar={person.avatar}
              size="xs"
              card={false}
            />
          ))}
        </VStack>
      }
    >
      {group}
    </HoverCard>
  );
}

function GroupFace({ name, id, avatar }: { name: string; id?: string; avatar?: string }) {
  const src = useAvatarUrl(avatar, id || name);
  return <Avatar name={name} src={src} shape={isAgentIdentity(id) ? "rounded" : "circle"} tooltip={name} />;
}

export function resolveMentionDisplayName(
  id: string,
  people?: Record<string, string>,
  fallbackResolve?: (memberId: string) => DirectoryPerson | undefined,
): string {
  if (id === "channel" || id === "all" || id === "here") return t("Everyone in channel");
  const builtin = resolveBuiltinIdentityName(id);
  if (builtin) return builtin;
  const explicit = people?.[id];
  if (explicit && explicit !== id) return explicit;
  const fromDir = fallbackResolve ? fallbackResolve(id)?.name : personName(id);
  if (fromDir) return fromDir;
  if (id.startsWith("agent:") && id.length > "agent:".length) return id.slice("agent:".length);
  return explicit || id;
}

export function formatMentionsText(text: string | undefined, people?: Record<string, string>): string {
  if (!text) return "";
  return text.replace(/(^|[^A-Za-z0-9_.:/-])@([A-Za-z0-9_.:-]+)/g, (full, prefix: string, memberId: string) => {
    const label = resolveMentionDisplayName(memberId, people);
    if (!label) return full;
    return `${prefix}@${label}`;
  });
}

export function PersonMention({
  id,
  people,
  principalId,
}: {
  id: string;
  people?: Record<string, string>;
  principalId?: string;
}) {
  const [open, setOpen] = useState(false);
  const directory = usePersonDirectory();
  if (id === "channel" || id === "all" || id === "here") {
    return <Token size="sm" color="blue" label={`@${t("Everyone in channel")}`} />;
  }
  const resolved = directory.resolve(id, people?.[id]);
  const displayName = resolveMentionDisplayName(id, people, (memberId) => directory.resolve(memberId));
  const highlight = Boolean(principalId && id === principalId);
  const isAgent = isAgentIdentity(id, resolved?.agent);
  const chip = <Token size="sm" color={highlight ? "blue" : isAgent ? "purple" : "default"} label={`@${displayName}`} />;
  return (
    <HoverCard
      onOpenChange={setOpen}
      placement="below"
      content={
        open ? (
          <PersonCardContent
            id={resolved?.id ?? id}
            name={displayName}
            avatar={resolved?.avatar}
            unit={resolved?.unit}
            agent={isAgent}
          />
        ) : null
      }
    >
      {chip}
    </HoverCard>
  );
}

export function useMentionInlinePlugins({
  people,
  principalId,
}: {
  people?: Record<string, string>;
  principalId?: string;
}): MarkdownInlinePlugin[] {
  return useMemo(
    () => [
      {
        pattern: /@([A-Za-z0-9_.:-]+)/g,
        getEndIndex: (text, match) => {
          const idx = match.index ?? 0;
          if (idx > 0 && /[A-Za-z0-9_.:/-]/.test(text[idx - 1])) return false;
          return idx + match[0].length;
        },
        render: (match, key) => (
          <PersonMention key={key} id={match[1]} people={people} principalId={principalId} />
        ),
      },
    ],
    [people, principalId],
  );
}
