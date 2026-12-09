import { Card } from "@astryxdesign/core/Card";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { useVoiceCaptions } from "../host";
import { t } from "../i18n";

function formatStamp(sec: number): string {
  const whole = Math.max(0, Math.floor(sec));
  return `${Math.floor(whole / 60)}:${String(whole % 60).padStart(2, "0")}`;
}

export function LiveCaptions({ callId }: { callId: string }) {
  const { items, status } = useVoiceCaptions(callId);
  const recent = items.slice(-8);

  return (
    <Card padding={3} width="100%" variant="muted">
      <VStack gap={2}>
        <HStack justify="between" align="center">
          <Text type="supporting" color="secondary" weight="semibold">
            {t("Live captions")}
          </Text>
          <Token
            label={
              status === "live"
                ? t("Transcribing live")
                : status === "unavailable"
                  ? t("Captions unavailable")
                  : t("Connecting captions")
            }
            size="sm"
          />
        </HStack>
        {recent.length === 0 ? (
          <Text type="supporting" color="secondary">
            {status === "unavailable"
              ? t("Voice gateway captions are not enabled on this workspace.")
              : t("Listening for speech on both lines...")}
          </Text>
        ) : (
          recent.map((item) => (
            <HStack key={item.seq} gap={2} align="center">
              <Token label={item.speaker} size="sm" />
              <Text type="supporting" color="secondary" hasTabularNumbers>
                {formatStamp(item.start)}
              </Text>
              <Text type="body">{item.text}</Text>
            </HStack>
          ))
        )}
      </VStack>
    </Card>
  );
}
