import type { StyleXStyles } from "@stylexjs/stylex";
import { BuildingOffice2Icon } from "@heroicons/react/24/outline";
import { useCallback, useState } from "react";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import { findElements } from "./enterprise";
import type { InputStatus } from "./fieldRules";
import { ReferenceDropdown, type ReferenceOption } from "./ReferenceDropdown";

type ElementInputProps = {
  control?: StyleXStyles;
  id: string;
  name?: string;
  stereotypes?: string[];
  label: string;
  description?: string;
  required?: boolean;
  labelHidden?: boolean;
  status?: InputStatus;
  onChange: (value: string) => void;
  onDismiss?: () => void;
};

export function ElementInput({
  id,
  name,
  stereotypes,
  label,
  description,
  required,
  labelHidden,
  status,
  onChange,
  onDismiss,
  control,
}: ElementInputProps) {
  const [picked, setPicked] = useState<ReferenceOption>();
  const resolved = useRead<Api.EnterpriseQueryResult>(
    id && !name && picked?.id !== id ? `/v1/enterprise-resolve?ids=${encodeURIComponent(id)}` : null,
  );
  const known = resolved.status === "ready" ? resolved.data.elements.find((element) => element.id === id)?.name : undefined;
  const kinds = (stereotypes ?? []).join(",");
  const loadOptions = useCallback(async (query: string) => {
    const items = await findElements(stereotypes, query);
    return {
      items: items.map((entry) => ({
        id: entry.id,
        label: entry.label,
        icon: BuildingOffice2Icon,
      })),
    };
  }, [kinds]);
  const selection = id ? { id, label: name ?? (picked?.id === id ? picked.label : known ?? id), icon: BuildingOffice2Icon } : null;
  return (
    <ReferenceDropdown
      label={label}
      labelHidden={labelHidden}
      description={description}
      required={required}
      status={status}
      control={control}
      startIcon={BuildingOffice2Icon}
      placeholder={t("Select…")}
      searchPlaceholder={t("Search organization…")}
      emptyText={t("Nothing in the organization matches")}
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
