import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { AdjustmentsHorizontalIcon, ArrowUturnLeftIcon, ArrowUturnRightIcon, SparklesIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type ReactNode, useState } from "react";
import { t } from "../../i18n";
import { Editor } from "./Editor";
import { PlanPanel } from "./PlanPanel";
import { useComposer, type Workspace } from "./useComposer";

const styles = stylex.create({
  title: { flex: "1 1 168px", minWidth: 124, maxWidth: 264 },
  request: { flex: "1 1 220px", minWidth: 120 },
});

export function Composer(props: Workspace & { scope: ReactNode; sourceTitle?: string }) {
  const [editing, edit] = useState(false);
  const [customizing, customize] = useState(false);
  const [trying, tryLayout] = useState(false);
  function close() { edit(false); customize(false); tryLayout(false); }
  const c = useComposer({ ...props, onSaved: saved => { close(); props.onSaved(saved); } });
  const busy = Boolean(c.working);
  const generating = c.working === "model";
  const tools = !props.saved || customizing || c.dirty || c.stale;
  const liveDraft = trying && tools && !editing && !busy && !c.conflict && !c.stale;
  const operable = !busy && (!tools && !c.conflict || liveDraft);
  const status = generating ? t("Composing view…") : !c.dirty ? t("Saved for me") :
    c.source === "model" ? t("AI preview") : c.source === "manual" ? t("Edited preview") :
    props.sourceTitle ? t("Based on") + " · " + props.sourceTitle : t("Layout draft");

  return (
    <VStack gap={3}>
      <VStack gap={2}>
        <HStack gap={2} wrap="wrap" vAlign="center">
          {tools ? (
            <>
              <VStack xstyle={styles.title}>
                <TextInput label={t("View name")} isLabelHidden placeholder={t("Name this view")} value={c.title} isDisabled={busy}
                  onChange={value => c.setTitle(value.slice(0, 60))} onEnter={() => void c.save()} />
              </VStack>
              <Button variant="primary" size="sm" label={props.saved ? t("Save changes") : t("Save as new tab")} isLoading={c.working === "saving"}
                isDisabled={busy || !c.canSave || !c.dirty} onClick={c.save} />
              {c.reset && <Button size="sm" variant="ghost" label={t("Restore saved layout")} isDisabled={busy} onClick={() => { c.reset?.(); close(); }} />}
              {!c.dirty && <Button size="sm" variant="ghost" label={t("Back to view")} isDisabled={busy} onClick={close} />}
            </>
          ) : (
            <Button size="sm" variant="ghost" label={t("Customize view")} icon={<Icon icon={AdjustmentsHorizontalIcon} size="sm" />}
              onClick={() => customize(true)} />
          )}
          <Text type="supporting" color="secondary" role="status">{status}</Text>
          <StackItem size="fill" />
          {tools && !editing && !c.stale && (
            <ToggleButton size="sm" label={t("Try with live records")} isPressed={liveDraft}
              isDisabled={busy || c.conflict} onPressedChange={tryLayout} />
          )}
          {props.scope}
        </HStack>
        {tools && !liveDraft && (
          <HStack gap={2} wrap="wrap" vAlign="center">
            {c.unavailable ? (
              <Text type="supporting" color="secondary">{t("No default AI model. You can edit the layout manually.")}</Text>
            ) : (
              <>
                <VStack xstyle={styles.request}>
                  <TextInput label={t("Describe the view")} isLabelHidden placeholder={t("Request a layout, or let AI suggest one")}
                    value={c.instruction} isDisabled={busy || !c.model}
                    onChange={value => c.setInstruction(value.slice(0, 360))} onEnter={() => void c.generate()} />
                </VStack>
                {generating ? <Button size="sm" variant="secondary" label={t("Stop")} onClick={c.stop} /> :
                  <Button size="sm" variant="secondary" label={c.instruction.trim() ? t("Apply with AI") : t("Suggest a view")}
                    icon={<Icon icon={SparklesIcon} size="sm" />} isDisabled={busy || !c.model || c.conflict} onClick={() => void c.generate()} />}
              </>
            )}
            <HStack gap={1} vAlign="center">
              <Button variant="ghost" size="sm" label={editing ? t("Preview full view") : t("Edit layout")} isDisabled={busy} onClick={() => edit(!editing)} />
              {(c.undo || c.redo) && (
                <>
                  <IconButton size="sm" variant="ghost" label={t("Undo")} icon={<Icon icon={ArrowUturnLeftIcon} size="sm" />} isDisabled={busy || !c.undo} onClick={c.undo} />
                  <IconButton size="sm" variant="ghost" label={t("Redo")} icon={<Icon icon={ArrowUturnRightIcon} size="sm" />} isDisabled={busy || !c.redo} onClick={c.redo} />
                </>
              )}
            </HStack>
          </HStack>
        )}
        {liveDraft && <Banner status="info" title={t("Working with live records")}
          description={t("Changes here update the original records. Leaving this mode does not undo them.")} />}
        {!props.canLoad && <Banner status="info" title={t("Personal views are unavailable. Saving is disabled.")} />}
        {c.stale && <Banner status="info" title={t("Saved fields changed. Review this preview before saving again.")} />}
        {c.conflict && (
          <HStack vAlign="center" gap={2} wrap="wrap">
            <Text>{t("A newer layout was saved elsewhere.")}</Text>
            <Button size="sm" variant="secondary" label={t("Load latest")} onClick={() => { c.reload(); close(); }} />
          </HStack>
        )}
        {c.failure && <Banner status="error" title={c.failure} />}
      </VStack>
      {tools && editing && !busy ? (
        <Editor fields={props.fields} plan={c.plan} change={c.change}
          preview={block => <PlanPanel key={JSON.stringify(block)} {...props} plan={[block]} operable={false} />} />
      ) : <PlanPanel key={JSON.stringify(c.plan)} {...props} plan={c.plan} operable={operable}
        onChange={tools && !busy && !liveDraft ? c.change : undefined} />}
    </VStack>
  );
}
