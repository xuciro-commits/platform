import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { ChevronLeftIcon, ChevronRightIcon } from "@heroicons/react/24/outline";
import { useState } from "react";
import { t } from "../../i18n";

export function useWindowed<T>(items: T[], size: number, label: string, scope = "") {
  const [position, move] = useState({ start: 0, scope });
  const start = position.scope === scope ? Math.min(position.start, Math.max(0, Math.floor((items.length - 1) / size) * size)) : 0;
  const end = Math.min(items.length, start + size);
  const pager = items.length > size && (
    <HStack gap={1} vAlign="center" hAlign="end">
      <Text type="supporting" color="secondary" hasTabularNumbers>{label} {start + 1}–{end} / {items.length}</Text>
      <IconButton variant="ghost" size="sm" label={t("Previous") + " · " + label} icon={<Icon icon={ChevronLeftIcon} size="sm" />} isDisabled={!start} onClick={() => move({ start: start - size, scope })} />
      <IconButton variant="ghost" size="sm" label={t("Next") + " · " + label} icon={<Icon icon={ChevronRightIcon} size="sm" />} isDisabled={end === items.length} onClick={() => move({ start: end, scope })} />
    </HStack>
  );
  return { visible: items.slice(start, end), pager };
}
