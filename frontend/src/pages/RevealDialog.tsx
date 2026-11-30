import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { t } from "../i18n";

export function RevealDialog({ title, secret, onClose }: { title: string; secret: string; onClose: () => void }) {
  return (
    <Dialog isOpen onOpenChange={(open) => !open && onClose()} width={580} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={title} onOpenChange={(open) => !open && onClose()} />}
        content={
          <LayoutContent>
            <VStack gap={3}>
              <Banner status="warning" title={t("Copy it now")} description={t("This secret is shown once. Store it somewhere safe; it cannot be shown again.")} />
              <CodeBlock code={secret} width="100%" isWrapped />
            </VStack>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} vAlign="center">
              <StackItem size="fill" />
              <Button label={t("Done")} variant="primary" onClick={onClose} />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}
