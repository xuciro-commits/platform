import type { StyleXStyles } from "@stylexjs/stylex";
import { useCallback, useState } from "react";
import { type Api, request, useRead } from "../host";
import { t } from "../i18n";
import { MemberLabel, PersonAvatar, PersonLabel, PersonStack, PersonValue } from "../semantic";
import type { InputStatus } from "./fieldRules";
import { ReferenceDropdown, type ReferenceOption } from "./ReferenceDropdown";

export { MemberLabel, PersonAvatar, PersonLabel, PersonStack as AvatarStack, PersonValue };

type MemberInputProps = {
  id: string;
  name?: string;
  label: string;
  description?: string;
  isRequired?: boolean;
  isLabelHidden?: boolean;
  status?: InputStatus;
  controlXstyle?: StyleXStyles;
  onChange: (value: string) => void;
  onDismiss?: () => void;
};

export function MemberInput({
  id,
  name,
  label,
  description,
  isRequired,
  isLabelHidden,
  status,
  controlXstyle,
  onChange,
  onDismiss,
}: MemberInputProps) {
  const directory = useRead<Api.MemberOption[]>("/v1/member-directory");
  const members = directory.status === "ready" ? directory.data : undefined;
  const [picked, setPicked] = useState<ReferenceOption>();
  const matchedName = members?.find((entry) => entry.id === id)?.name;
  const selectedLabel = name ?? matchedName ?? (picked?.id === id ? picked.label : t("Unnamed member"));
  const selection = id
    ? {
        id,
        label: selectedLabel,
        icon: <PersonAvatar name={selectedLabel} id={id} size="xs" />,
      }
    : null;
  const loadOptions = useCallback(async (query: string) => {
    const lower = query.trim().toLocaleLowerCase();
    const list = members ?? await request<Api.MemberOption[]>("/v1/member-directory");
    const items = list
      .filter((member) => !lower || member.name.toLocaleLowerCase().includes(lower) || member.id.toLocaleLowerCase().includes(lower))
      .map((member) => ({
        id: member.id,
        label: member.name,
        icon: <PersonAvatar name={member.name} id={member.id} size="xs" />,
      }));
    return { items, total: list.length };
  }, [members]);

  return (
    <ReferenceDropdown
      label={label}
      labelHidden={isLabelHidden}
      description={description}
      required={isRequired}
      status={status}
      control={controlXstyle}
      startIcon={selection ? <PersonAvatar name={selection.label} id={selection.id} size="xs" /> : undefined}
      placeholder={t("Select…")}
      searchPlaceholder={t("Search members…")}
      emptyText={directory.status === "loading" ? t("Loading…") : directory.status === "ready" ? t("No matching members") : t("Members could not be searched")}
      value={selection}
      loadOptions={loadOptions}
      onChange={(next) => {
        setPicked(next ?? undefined);
        onChange(next?.id ?? "");
      }}
      onDismiss={onDismiss}
    />
  );
}
