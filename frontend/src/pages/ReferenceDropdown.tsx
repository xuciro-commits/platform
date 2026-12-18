import { Button } from "@astryxdesign/core/Button";
import { ComplexSelector, type ComplexSelectorHandle } from "@astryxdesign/core/ComplexSelector";
import { Divider } from "@astryxdesign/core/Divider";
import { Icon, type IconType } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SelectorOption } from "@astryxdesign/core/Selector";
import { Spinner } from "@astryxdesign/core/Spinner";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { colorVars, radiusVars, spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import { CheckIcon, MagnifyingGlassIcon, PlusIcon, XMarkIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type KeyboardEvent, type ReactNode, useEffect, useId, useRef, useState } from "react";
import { t } from "../i18n";
import type { InputStatus } from "./fieldRules";

export type ReferenceOption = {
  id: string;
  label: string;
  description?: string;
  icon?: ReactNode | IconType;
};

export type ReferenceSearchPage = {
  items: ReferenceOption[];
  total?: number;
  createLabel?: string;
};

export type ReferenceLoader = {
  (query: string): Promise<ReferenceSearchPage>;
};

type ReferenceDropdownProps = {
  label: string;
  labelHidden?: boolean;
  description?: string;
  required?: boolean;
  disabled?: boolean;
  disabledMessage?: string;
  status?: InputStatus;
  control?: stylex.StyleXStyles;
  placeholder: string;
  searchPlaceholder: string;
  emptyText: string;
  value: ReferenceOption | null;
  startIcon?: ReactNode | IconType;
  createLabel?: string;
  loadOptions: ReferenceLoader;
  onChange: (option: ReferenceOption | null) => void;
  onCreate?: (query: string) => void;
  onDismiss?: () => void;
};

const styles = stylex.create({
  popup: {
    padding: 0,
    minWidth: 296,
    maxWidth: 420,
    overflow: "hidden",
  },
  searchControl: {
    borderColor: "transparent",
    backgroundColor: colorVars["--color-background-muted"],
  },
  listbox: {
    maxHeight: 268,
  },
  optionRow: {
    borderRadius: radiusVars["--radius-element"],
    cursor: "pointer",
    userSelect: "none",
  },
  optionHighlighted: {
    backgroundColor: colorVars["--color-overlay-hover"],
  },
  optionSelected: {
    backgroundColor: colorVars["--color-background-muted"],
  },
  optionFill: {
    minWidth: 0,
  },
  footerHint: {
    paddingInline: spacingVars["--spacing-3"],
    paddingBlock: spacingVars["--spacing-1-5"],
  },
});

function DropdownPanel({
  label,
  required,
  value,
  initialQuery = "",
  searchPlaceholder,
  emptyText,
  initialCreateLabel,
  loadOptions,
  onPick,
  onClear,
  onClose,
  onCreate,
}: {
  label: string;
  required?: boolean;
  value: ReferenceOption | null;
  initialQuery?: string;
  searchPlaceholder: string;
  emptyText: string;
  initialCreateLabel?: string;
  loadOptions: ReferenceLoader;
  onPick: (option: ReferenceOption) => void;
  onClear: () => void;
  onClose: () => void;
  onCreate?: (query: string) => void;
}) {
  const listboxId = useId();
  const [query, setQuery] = useState(initialQuery);
  const [items, setItems] = useState<ReferenceOption[]>([]);
  const [total, setTotal] = useState<number>();
  const [resolvedCreate, setResolvedCreate] = useState(initialCreateLabel ?? "");
  const [loading, setLoading] = useState(true);
  const [highlighted, setHighlighted] = useState(0);
  const requestSeq = useRef(0);

  useEffect(() => {
    if (initialCreateLabel) setResolvedCreate(initialCreateLabel);
  }, [initialCreateLabel]);

  useEffect(() => {
    const seq = ++requestSeq.current;
    setLoading(true);
    const trimmed = query.trim();
    const timer = window.setTimeout(() => {
      void loadOptions(trimmed).then((page) => {
        if (seq !== requestSeq.current) return;
        const merged = !trimmed && value && !page.items.some((entry) => entry.id === value.id)
          ? [value, ...page.items]
          : page.items;
        setItems(merged);
        setTotal(page.total);
        if (page.createLabel !== undefined) setResolvedCreate(page.createLabel);
        setHighlighted(0);
        setLoading(false);
      }).catch(() => {
        if (seq !== requestSeq.current) return;
        setItems([]);
        setTotal(undefined);
        setLoading(false);
      });
    }, trimmed ? 90 : 0);
    return () => window.clearTimeout(timer);
  }, [query, loadOptions, value?.id, value?.label]);

  const createLabel = onCreate ? resolvedCreate : "";
  const hasCreate = Boolean(createLabel && onCreate);
  const totalChoices = items.length + (hasCreate ? 1 : 0);
  const clampedHighlight = totalChoices > 0 ? Math.min(highlighted, totalChoices - 1) : -1;

  const handleKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (event.key === "ArrowDown") {
      if (totalChoices === 0) return;
      event.preventDefault();
      setHighlighted((prev) => (prev + 1) % totalChoices);
      return;
    }
    if (event.key === "ArrowUp") {
      if (totalChoices === 0) return;
      event.preventDefault();
      setHighlighted((prev) => (prev - 1 + totalChoices) % totalChoices);
      return;
    }
    if (event.key === "Enter") {
      if (event.metaKey || event.ctrlKey) {
        onClose();
        return;
      }
      if (clampedHighlight < 0) return;
      event.preventDefault();
      event.stopPropagation();
      if (clampedHighlight < items.length) {
        onPick(items[clampedHighlight]);
      } else if (hasCreate) {
        onCreate?.(query.trim());
      }
    }
  };

  return (
    <VStack gap={0}>
      <HStack gap={1.5} vAlign="center" padding={1.5}>
        <StackItem size="fill">
          <TextInput
            label={t("Search options")}
            isLabelHidden
            size="sm"
            hasAutoFocus
            hasClear
            startIcon={MagnifyingGlassIcon}
            placeholder={searchPlaceholder}
            value={query}
            onChange={setQuery}
            onKeyDown={handleKeyDown}
            controlXstyle={styles.searchControl}
            aria-controls={listboxId}
          />
        </StackItem>
        {loading && <Spinner size="sm" />}
        {!required && value && (
          <Button
            variant="ghost"
            size="sm"
            icon={<Icon icon={XMarkIcon} size="sm" />}
            label={t("Clear selection")}
            onClick={onClear}
          />
        )}
      </HStack>
      <Divider />
      <VStack id={listboxId} role="listbox" aria-label={label} isScrollable padding={1} gap={0.5} xstyle={styles.listbox}>
        {items.map((item, index) => {
          const isSelected = value?.id === item.id;
          const isActive = clampedHighlight === index;
          return (
            <HStack
              key={item.id}
              role="option"
              aria-selected={isSelected}
              gap={2}
              vAlign="center"
              paddingInline={2}
              paddingBlock={1.5}
              onMouseEnter={() => setHighlighted(index)}
              onClick={() => onPick(item)}
              xstyle={[styles.optionRow, isActive && styles.optionHighlighted, isSelected && styles.optionSelected]}
            >
              <StackItem size="fill" xstyle={styles.optionFill}>
                <SelectorOption icon={item.icon} label={item.label} description={item.description} />
              </StackItem>
              {isSelected && <Icon icon={CheckIcon} size="sm" color="primary" />}
            </HStack>
          );
        })}
        {!loading && items.length === 0 && (
          <VStack padding={3} hAlign="center">
            <Text type="supporting" color="secondary">{emptyText}</Text>
          </VStack>
        )}
      </VStack>
      {total !== undefined && total > items.length && items.length > 0 && (
        <>
          <Divider />
          <VStack xstyle={styles.footerHint}>
            <Text type="supporting" color="secondary">
              {t("Showing {shown} of {total} — type above to search all")
                .replace("{shown}", String(items.length))
                .replace("{total}", String(total))}
            </Text>
          </VStack>
        </>
      )}
      {hasCreate && (
        <>
          <Divider />
          <VStack padding={1}>
            <HStack
              role="option"
              aria-selected={false}
              gap={2}
              vAlign="center"
              paddingInline={2}
              paddingBlock={1.5}
              onMouseEnter={() => setHighlighted(items.length)}
              onClick={() => onCreate?.(query.trim())}
              xstyle={[styles.optionRow, clampedHighlight === items.length && styles.optionHighlighted]}
            >
              <Icon icon={PlusIcon} size="sm" color="secondary" />
              <Text type="body">{createLabel}</Text>
            </HStack>
          </VStack>
        </>
      )}
    </VStack>
  );
}

export function ReferenceDropdown({
  label,
  labelHidden,
  description,
  required,
  disabled,
  disabledMessage,
  status,
  control,
  placeholder,
  searchPlaceholder,
  emptyText,
  value,
  startIcon,
  createLabel,
  loadOptions,
  onChange,
  onCreate,
  onDismiss,
}: ReferenceDropdownProps) {
  const handleRef = useRef<ComplexSelectorHandle>(null);
  const suppressDismissRef = useRef(false);
  const [seededQuery, setSeededQuery] = useState("");

  return (
    <ComplexSelector
      handleRef={handleRef}
      label={label}
      isLabelHidden={labelHidden}
      description={description}
      isRequired={required}
      isDisabled={disabled}
      disabledMessage={disabledMessage}
      status={status}
      controlXstyle={control}
      startIcon={startIcon}
      value={value?.id ?? ""}
      triggerLabel={value?.label || undefined}
      placeholder={placeholder}
      contentXstyle={styles.popup}
      onKeyDown={(event) => {
        if (disabled || handleRef.current?.isOpen()) return;
        if (event.key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) {
          event.preventDefault();
          setSeededQuery(event.key);
          handleRef.current?.open();
        }
      }}
      onOpenChange={(isOpen) => {
        if (isOpen) {
          suppressDismissRef.current = false;
          return;
        }
        setSeededQuery("");
        if (!suppressDismissRef.current) {
          onDismiss?.();
        }
      }}
    >
      {(_current, commit, close, state) =>
        state.isOpen ? (
          <DropdownPanel
            label={label}
            required={required}
            value={value}
            initialQuery={seededQuery}
            searchPlaceholder={searchPlaceholder}
            emptyText={emptyText}
            initialCreateLabel={createLabel}
            loadOptions={loadOptions}
            onPick={(option) => {
              suppressDismissRef.current = true;
              commit(option.id);
              onChange(option);
              close();
            }}
            onClear={() => {
              suppressDismissRef.current = true;
              commit("");
              onChange(null);
              close();
            }}
            onClose={() => {
              suppressDismissRef.current = true;
              close();
            }}
            onCreate={onCreate ? (query) => {
              suppressDismissRef.current = true;
              close();
              onCreate(query);
            } : undefined}
          />
        ) : null
      }
    </ComplexSelector>
  );
}
