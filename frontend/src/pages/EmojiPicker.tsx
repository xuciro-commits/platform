import { Button } from "@astryxdesign/core/Button";
import { Grid } from "@astryxdesign/core/Grid";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Popover } from "@astryxdesign/core/Popover";
import { ScrollableArea } from "@astryxdesign/core/ScrollableArea";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import * as stylex from "@stylexjs/stylex";
import { type ReactNode, useMemo, useState } from "react";
import { t } from "../i18n";

type EmojiCategory = "work" | "smileys" | "gestures" | "objects" | "symbols";

type EmojiEntry = {
  emoji: string;
  nameKey: string;
  category: EmojiCategory;
  keywords: string;
};

export const quickWorkEmojis: { emoji: string; labelKey: string }[] = [
  { emoji: "👍", labelKey: "Thumbs up" },
  { emoji: "✅", labelKey: "Done" },
  { emoji: "👀", labelKey: "Looking into it" },
  { emoji: "❤️", labelKey: "Thanks" },
  { emoji: "🎉", labelKey: "Celebrate" },
  { emoji: "🚀", labelKey: "Ship it" },
];

const emojiCatalog: EmojiEntry[] = [
  { emoji: "👍", nameKey: "Thumbs up", category: "work", keywords: "thumbs up approve ok good agree yes" },
  { emoji: "✅", nameKey: "Done", category: "work", keywords: "done check complete pass green verified" },
  { emoji: "👀", nameKey: "Looking into it", category: "work", keywords: "eyes looking review watch inspect" },
  { emoji: "❤️", nameKey: "Thanks", category: "work", keywords: "heart love thanks appreciate" },
  { emoji: "🎉", nameKey: "Celebrate", category: "work", keywords: "party celebrate tada congrats launch" },
  { emoji: "🚀", nameKey: "Ship it", category: "work", keywords: "rocket ship deploy launch fast release" },
  { emoji: "🔥", nameKey: "Fire", category: "work", keywords: "fire hot urgent lit awesome" },
  { emoji: "💯", nameKey: "100 points", category: "work", keywords: "100 hundred perfect full score" },
  { emoji: "🙌", nameKey: "Raised hands", category: "work", keywords: "hooray hands praise team great" },
  { emoji: "👏", nameKey: "Applause", category: "work", keywords: "clap applause bravo well done" },
  { emoji: "🙏", nameKey: "Appreciated", category: "work", keywords: "pray thank you please grateful" },
  { emoji: "💡", nameKey: "Idea", category: "work", keywords: "bulb idea tip insight solution" },
  { emoji: "📌", nameKey: "Pinned note", category: "work", keywords: "pin pushpin important keep" },
  { emoji: "⚠️", nameKey: "Warning", category: "work", keywords: "warning alert caution risk attention" },
  { emoji: "🛠️", nameKey: "Fixing", category: "work", keywords: "tools wrench hammer fix maintenance build" },
  { emoji: "⏳", nameKey: "In progress", category: "work", keywords: "hourglass waiting timer pending" },
  { emoji: "🎯", nameKey: "On target", category: "work", keywords: "dart target bullseye goal focus" },
  { emoji: "📈", nameKey: "Trending up", category: "work", keywords: "chart growth up metricskpi" },

  { emoji: "😀", nameKey: "Grinning", category: "smileys", keywords: "smile happy grin joy" },
  { emoji: "😄", nameKey: "Smiling", category: "smileys", keywords: "smile laugh cheerful" },
  { emoji: "😁", nameKey: "Beaming", category: "smileys", keywords: "beam grin happy" },
  { emoji: "😂", nameKey: "Laughing", category: "smileys", keywords: "laugh tears lol funny" },
  { emoji: "🙂", nameKey: "Slight smile", category: "smileys", keywords: "smile friendly polite" },
  { emoji: "😉", nameKey: "Wink", category: "smileys", keywords: "wink playful gotcha" },
  { emoji: "😊", nameKey: "Warm smile", category: "smileys", keywords: "blush warm kind" },
  { emoji: "🤩", nameKey: "Star-struck", category: "smileys", keywords: "star amazed excited wow" },
  { emoji: "😎", nameKey: "Cool", category: "smileys", keywords: "sunglasses cool confident smooth" },
  { emoji: "🤔", nameKey: "Thinking", category: "smileys", keywords: "think hmm question consider" },
  { emoji: "🫡", nameKey: "Salute", category: "smileys", keywords: "salute roger copy aye" },
  { emoji: "🤝", nameKey: "Handshake", category: "smileys", keywords: "handshake deal partner agreed" },
  { emoji: "😅", nameKey: "Relief", category: "smileys", keywords: "sweat phew close call relief" },
  { emoji: "😮", nameKey: "Surprised", category: "smileys", keywords: "wow surprised oh" },
  { emoji: "😴", nameKey: "Offline", category: "smileys", keywords: "sleep zzz rest night" },
  { emoji: "🤯", nameKey: "Mind blown", category: "smileys", keywords: "mind blown shock incredible" },
  { emoji: "🥳", nameKey: "Party", category: "smileys", keywords: "party celebrate birthday milestone" },
  { emoji: "🥲", nameKey: "Bittersweet", category: "smileys", keywords: "tear smile touching" },

  { emoji: "👌", nameKey: "OK hand", category: "gestures", keywords: "ok fine exact neat" },
  { emoji: "✌️", nameKey: "Victory", category: "gestures", keywords: "peace victory two" },
  { emoji: "💪", nameKey: "Strong", category: "gestures", keywords: "muscle strong effort power" },
  { emoji: "👋", nameKey: "Wave", category: "gestures", keywords: "wave hello hi bye welcome" },
  { emoji: "✍️", nameKey: "Writing", category: "gestures", keywords: "write draft sign edit note" },
  { emoji: "🫶", nameKey: "Heart hands", category: "gestures", keywords: "heart hands care support" },
  { emoji: "👆", nameKey: "Point up", category: "gestures", keywords: "up above this" },
  { emoji: "👇", nameKey: "Point down", category: "gestures", keywords: "down below details" },
  { emoji: "👉", nameKey: "Point right", category: "gestures", keywords: "right next see link" },
  { emoji: "✋", nameKey: "Hold on", category: "gestures", keywords: "stop hold wait pause" },
  { emoji: "🤞", nameKey: "Fingers crossed", category: "gestures", keywords: "luck hope crossed" },
  { emoji: "🫡", nameKey: "Acknowledged", category: "gestures", keywords: "ack copy received" },

  { emoji: "📦", nameKey: "Package", category: "objects", keywords: "box package shipment delivery release" },
  { emoji: "📋", nameKey: "Clipboard", category: "objects", keywords: "clipboard checklist order audit" },
  { emoji: "📄", nameKey: "Document", category: "objects", keywords: "file doc contract invoice spec" },
  { emoji: "📊", nameKey: "Bar chart", category: "objects", keywords: "report stats data analytics dashboard" },
  { emoji: "📅", nameKey: "Schedule", category: "objects", keywords: "calendar date deadline meeting" },
  { emoji: "⏰", nameKey: "Alarm", category: "objects", keywords: "clock time reminder due urgent" },
  { emoji: "🔒", nameKey: "Locked", category: "objects", keywords: "lock security private freeze" },
  { emoji: "🔑", nameKey: "Key", category: "objects", keywords: "key access token permission" },
  { emoji: "🧪", nameKey: "Testing", category: "objects", keywords: "test lab experiment qa verify" },
  { emoji: "🐛", nameKey: "Bug", category: "objects", keywords: "bug defect issue glitch" },
  { emoji: "🛡️", nameKey: "Protected", category: "objects", keywords: "shield security guard safe" },
  { emoji: "🏆", nameKey: "Trophy", category: "objects", keywords: "win award champion milestone" },
  { emoji: "📣", nameKey: "Announcement", category: "objects", keywords: "megaphone broadcast notice news" },
  { emoji: "☕", nameKey: "Coffee", category: "objects", keywords: "coffee tea break morning" },
  { emoji: "🧾", nameKey: "Receipt", category: "objects", keywords: "receipt billing finance voucher" },
  { emoji: "🏭", nameKey: "Factory", category: "objects", keywords: "plant production manufacturing line" },
  { emoji: "🚚", nameKey: "Logistics", category: "objects", keywords: "truck shipping freight transit" },
  { emoji: "💰", nameKey: "Budget", category: "objects", keywords: "money cost price revenue margin" },

  { emoji: "✨", nameKey: "Sparkles", category: "symbols", keywords: "sparkles clean polish new magic ai" },
  { emoji: "⭐", nameKey: "Star", category: "symbols", keywords: "star favorite bookmark highlight" },
  { emoji: "🟢", nameKey: "Green status", category: "symbols", keywords: "green healthy online pass go" },
  { emoji: "🟡", nameKey: "Yellow status", category: "symbols", keywords: "yellow caution pending watch" },
  { emoji: "🔴", nameKey: "Red status", category: "symbols", keywords: "red blocker error stop incident" },
  { emoji: "🔵", nameKey: "Blue status", category: "symbols", keywords: "blue info active" },
  { emoji: "➕", nameKey: "Plus", category: "symbols", keywords: "add plus create more" },
  { emoji: "➖", nameKey: "Minus", category: "symbols", keywords: "minus remove subtract" },
  { emoji: "❓", nameKey: "Question", category: "symbols", keywords: "question ask help doubt" },
  { emoji: "❗", nameKey: "Important", category: "symbols", keywords: "exclamation urgent priority" },
  { emoji: "🔁", nameKey: "Sync", category: "symbols", keywords: "repeat loop retry sync" },
  { emoji: "☑️", nameKey: "Checked", category: "symbols", keywords: "checkbox ballot selected" },
];

const styles = stylex.create({
  scrollBox: { maxHeight: 220 },
});

export function EmojiPickerPopover({
  label,
  placement = "below",
  alignment = "end",
  onSelect,
  onOpenChange,
  children,
}: {
  label: string;
  placement?: "above" | "below" | "start" | "end";
  alignment?: "start" | "center" | "end";
  onSelect: (emoji: string) => void;
  onOpenChange?: (open: boolean) => void;
  children: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [category, setCategory] = useState<EmojiCategory>("work");

  const handleOpenChange = (next: boolean) => {
    setOpen(next);
    if (!next) setQuery("");
    onOpenChange?.(next);
  };

  const pick = (emoji: string) => {
    onSelect(emoji);
    handleOpenChange(false);
  };

  const needle = query.trim().toLocaleLowerCase();
  const filtered = useMemo(() => {
    if (!needle) {
      return emojiCatalog.filter((entry) => entry.category === category);
    }
    const seen = new Set<string>();
    return emojiCatalog.filter((entry) => {
      if (seen.has(entry.emoji)) return false;
      const localized = t(entry.nameKey).toLocaleLowerCase();
      const matched =
        entry.emoji.includes(needle) ||
        entry.nameKey.toLocaleLowerCase().includes(needle) ||
        localized.includes(needle) ||
        entry.keywords.includes(needle);
      if (matched) seen.add(entry.emoji);
      return matched;
    });
  }, [needle, category]);

  return (
    <Popover
      label={label}
      isOpen={open}
      onOpenChange={handleOpenChange}
      placement={placement}
      alignment={alignment}
      width={316}
      padding={3}
      content={
        <VStack gap={2}>
          <HStack gap={1} hAlign="between" vAlign="center">
            {quickWorkEmojis.map((item) => (
              <Button
                key={item.emoji}
                size="sm"
                variant="secondary"
                label={item.emoji}
                aria-label={`${item.emoji} ${t(item.labelKey)}`}
                onClick={() => pick(item.emoji)}
              />
            ))}
          </HStack>

          <TextInput
            label={t("Search emoji")}
            isLabelHidden
            placeholder={t("Search emoji…")}
            value={query}
            onChange={setQuery}
          />

          {!needle && (
            <SegmentedControl
              size="sm"
              label={t("Emoji category")}
              value={category}
              onChange={(val) => setCategory(val as EmojiCategory)}
            >
              <SegmentedControlItem value="work" label={t("Work")} />
              <SegmentedControlItem value="smileys" label={t("Smileys")} />
              <SegmentedControlItem value="gestures" label={t("Gestures")} />
              <SegmentedControlItem value="objects" label={t("Items")} />
              <SegmentedControlItem value="symbols" label={t("Symbols")} />
            </SegmentedControl>
          )}

          <ScrollableArea label={label} xstyle={styles.scrollBox}>
            {filtered.length === 0 ? (
              <HStack padding={2} hAlign="center">
                <Text type="supporting" color="secondary">{t("No matching emoji")}</Text>
              </HStack>
            ) : (
              <Grid columns={6} gap={1}>
                {filtered.map((entry) => (
                  <Button
                    key={`${entry.category}-${entry.emoji}-${entry.nameKey}`}
                    size="sm"
                    variant="ghost"
                    label={entry.emoji}
                    aria-label={`${entry.emoji} ${t(entry.nameKey)}`}
                    onClick={() => pick(entry.emoji)}
                  />
                ))}
              </Grid>
            )}
          </ScrollableArea>
        </VStack>
      }
    >
      {children}
    </Popover>
  );
}
