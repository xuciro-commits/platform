import type { IconType } from "@astryxdesign/core/Icon";
import {
  ChatBubbleLeftRightIcon,
  ChatBubbleOvalLeftEllipsisIcon,
  FolderIcon,
  FolderOpenIcon,
  HashtagIcon,
  LockClosedIcon,
  MicrophoneIcon,
  Squares2X2Icon,
  UserIcon,
  UsersIcon,
} from "@heroicons/react/24/outline";
import {
  ChatBubbleLeftRightIcon as ChatBubbleLeftRightSolidIcon,
  ChatBubbleOvalLeftEllipsisIcon as ChatBubbleOvalLeftEllipsisSolidIcon,
  LockClosedIcon as LockClosedSolidIcon,
  MicrophoneIcon as MicrophoneSolidIcon,
} from "@heroicons/react/24/solid";
import { createElement, type SVGProps } from "react";
import { t } from "../i18n";

const wecomOutlinePath =
  "m17.326 8.158l-.003-.007a6.6 6.6 0 0 0-1.178-1.674c-1.266-1.307-3.067-2.19-5.102-2.417a9.3 9.3 0 0 0-2.124 0h-.001c-2.061.228-3.882 1.107-5.14 2.405a6.7 6.7 0 0 0-1.194 1.682A5.7 5.7 0 0 0 2 10.657c0 1.106.332 2.218.988 3.201l.006.01c.391.594 1.092 1.39 1.637 1.83l.983.793l-.208.875l.527-.267l.708-.358l.761.225c.467.137.955.227 1.517.29h.005q.515.06 1.026.059c.355 0 .724-.02 1.095-.06a9 9 0 0 0 1.346-.258c.095.7.43 1.337.932 1.81c-.658.208-1.352.358-2.061.436c-.442.048-.883.072-1.312.072q-.627 0-1.253-.072a10.7 10.7 0 0 1-1.861-.36l-2.84 1.438s-.29.131-.44.131c-.418 0-.702-.285-.702-.704c0-.252.067-.598.128-.84l.394-1.653c-.728-.586-1.563-1.544-2.052-2.287A7.76 7.76 0 0 1 0 10.658a7.7 7.7 0 0 1 .787-3.39a8.7 8.7 0 0 1 1.551-2.19c1.61-1.665 3.878-2.73 6.359-3.006a11.3 11.3 0 0 1 2.565 0c2.47.275 4.712 1.353 6.323 3.017a8.6 8.6 0 0 1 1.539 2.192c.466.945.769 1.937.769 2.978a3.06 3.06 0 0 0-2-.005c-.001-.644-.189-1.329-.564-2.09zm4.125 6.977l-.024-.024l-.024-.018l-.024-.018l-.096-.095a4.24 4.24 0 0 1-1.169-2.192q0-.038-.006-.075l-.006-.056l-.035-.144a1.3 1.3 0 0 0-.358-.61a1.386 1.386 0 0 0-1.957 0a1.4 1.4 0 0 0 0 1.963c.191.191.418.311.668.371c.024.012.06.012.084.012q.019 0 .041.006q.023.005.042.006a4.24 4.24 0 0 1 2.231 1.186c.048.048.096.095.131.143a.323.323 0 0 0 .466 0a.35.35 0 0 0 .036-.455m-1.05 4.37l-.025.025c-.119.096-.31.096-.453-.036a.326.326 0 0 1 0-.467c.047-.036.094-.083.141-.13l.002-.002a4.27 4.27 0 0 0 1.187-2.28q.005-.024.006-.043c0-.024 0-.06.012-.084a1.386 1.386 0 0 1 2.326-.67a1.4 1.4 0 0 1 0 1.964c-.167.18-.382.299-.608.359l-.143.036l-.057.005q-.035.006-.075.007a4.2 4.2 0 0 0-2.183 1.173l-.095.096q-.009.01-.018.024t-.018.024m-4.392-1.053l.024.024l.024.018q.015.009.024.018l.096.096a4.25 4.25 0 0 1 1.169 2.19q0 .04.006.076q.005.03.006.057l.035.143c.06.228.18.443.358.611c.537.539 1.42.539 1.957 0a1.4 1.4 0 0 0 0-1.964a1.4 1.4 0 0 0-.668-.371c-.024-.012-.06-.012-.084-.012q-.018 0-.041-.006l-.042-.006a4.25 4.25 0 0 1-2.231-1.185a1.4 1.4 0 0 1-.131-.144a.323.323 0 0 0-.466 0a.325.325 0 0 0-.036.455m1.039-4.358l.024-.024a.32.32 0 0 1 .453.035a.326.326 0 0 1 0 .467c-.047.036-.094.083-.141.13l-.002.002a4.27 4.27 0 0 0-1.187 2.281l-.006.042c0 .024 0 .06-.012.084a1.386 1.386 0 0 1-2.326.67a1.4 1.4 0 0 1 0-1.963c.166-.18.381-.3.608-.36l.143-.035q.026 0 .056-.006q.037-.005.075-.006a4.2 4.2 0 0 0 2.183-1.174l.096-.095l.018-.025z";

const wecomFilledPath =
  "M12 1c6.075 0 11 4.925 11 11s-4.925 11-11 11S1 18.075 1 12S5.925 1 12 1m3.52 15.49a.35.35 0 0 0-.24.1c-.14.13-.16.34.02.53l.07.07c.44.44.74.99.85 1.57c0 .02.04.23.04.23c.05.19.15.37.29.5c.21.21.51.34.82.34c.3 0 .59-.12.8-.33c.44-.44.44-1.16 0-1.61c-.15-.15-.34-.26-.53-.3l-.15-.03c-.61-.11-1.17-.41-1.62-.86c-.03-.03-.07-.07-.1-.11c-.06-.074-.16-.1-.25-.1M11 4.75c-2.117 0-4.264.77-5.75 2.31C4.111 8.246 3.5 9.72 3.5 11.24c0 1.06.3 2.12.88 3.06c.47.695.993 1.371 1.66 1.89l-.384 1.624a.6.6 0 0 0 .856.673L8.64 17.41c.53.166 1.08.234 1.63.3a8.3 8.3 0 0 0 1.7-.03l.38-.05q.283-.046.564-.112a2.33 2.33 0 0 1-.92-1.605l-.254.037c-.62.067-1.232.03-1.85-.04c-.43-.057-.838-.185-1.25-.31l-1.02.5l.23-.67l-.74-.6c-.513-.401-.917-.934-1.28-1.47c-.4-.65-.61-1.38-.61-2.11c0-1.08.456-2.119 1.26-2.97c1.158-1.198 2.854-1.78 4.5-1.78c1.54 0 3.108.513 4.24 1.58c.365.365.707.75.95 1.21c.177.354.338.722.424 1.107a2.34 2.34 0 0 1 1.811.123c-.075-.716-.33-1.4-.665-2.04c-.329-.62-.776-1.155-1.27-1.65c-1.468-1.38-3.471-2.08-5.47-2.08m9.37 9.77a1.136 1.136 0 0 0-1.1.86l-.03.15a3.1 3.1 0 0 1-.86 1.63c-.04.03-.07.07-.11.1c-.14.13-.14.35 0 .49c.07.06.17.1.26.1h.01c.07 0 .15-.02.26-.13l.07-.07c.44-.44.99-.74 1.57-.85c.023 0 .227-.04.23-.04c.2-.06.37-.16.5-.3c.44-.44.44-1.17 0-1.61c-.21-.21-.5-.33-.8-.33m-4.21-1.07c-.08 0-.16.03-.27.14l-.07.07c-.44.44-.99.74-1.57.85c-.02 0-.23.04-.23.04c-.2.06-.37.16-.5.3c-.44.44-.44 1.17 0 1.61c.21.21.51.34.82.34c.3 0 .59-.12.8-.33c.15-.16.25-.34.29-.53a.4.4 0 0 0 .03-.16c.11-.61.41-1.18.86-1.63c.03-.03.06-.06.1-.09c.146-.115.13-.36 0-.49a.34.34 0 0 0-.26-.12m1.18-1.97c-.3 0-.59.12-.8.33c-.44.44-.44 1.16 0 1.61c.15.15.34.26.53.3c.054.006.144.029.15.03c.61.12 1.17.41 1.62.86c.03.03.07.07.1.11c.08.08.16.1.25.1c.1 0 .16-.04.23-.11c.12-.13.14-.32-.02-.52l-.08-.08c-.44-.44-.74-.99-.85-1.57c0-.02-.04-.23-.04-.23c-.05-.19-.15-.37-.29-.5c-.21-.21-.5-.33-.8-.33";

const dingtalkOutlinePath =
  "m27.36 28.8l-1.58 5.64h4.68l-2.7 8.84l9.87-12.5h-4.7l5.86-10.07a3.44 3.44 0 0 0-1.68-4.91l-27-11a1 1 0 0 0-1.38.89c-.16 5.73 3 7.94 4.07 8.33s13.51 5 13.51 5l-14.51-3.2a.5.5 0 0 0-.59.64c.63 2 2.54 6.89 6 7l9.12.29l-9.55 1.4a.5.5 0 0 0-.37.74c.89 1.54 3.43 5.11 7.24 4.11Z";

const dingtalkFilledPath =
  "M573.7 252.5C422.5 197.4 201.3 96.7 201.3 96.7c-15.7-4.1-17.9 11.1-17.9 11.1c-5 61.1 33.6 160.5 53.6 182.8c19.9 22.3 319.1 113.7 319.1 113.7S326 357.9 270.5 341.9c-55.6-16-37.9 17.8-37.9 17.8c11.4 61.7 64.9 131.8 107.2 138.4c42.2 6.6 220.1 4 220.1 4s-35.5 4.1-93.2 11.9c-42.7 5.8-97 12.5-111.1 17.8c-33.1 12.5 24 62.6 24 62.6c84.7 76.8 129.7 50.5 129.7 50.5c33.3-10.7 61.4-18.5 85.2-24.2L565 743.1h84.6L603 928l205.3-271.9H700.8l22.3-38.7c.3.5.4.8.4.8S799.8 496.1 829 433.8l.6-1h-.1c5-10.8 8.6-19.7 10-25.8c17-71.3-114.5-99.4-265.8-154.5";

const feishuBodyPath =
  "M17 29c4 0 8-2.066 11-5.593C36 14 41.424 16.817 44 18c-5.5 3-3.5 11.623-11 18c-4.618 3.926-9.506 5.014-14 5c-6.477-.02-12.138-3.236-15-5.594V17";
const feishuWingPath = "M33.595 17c-.755-2.297-2.74-7.06-6-10h-16C15.217 10.676 23 16 27 24";
const feishuRibCurvePath = "M4 17C8.25 23.2 19.6 33.4 26.9 34.8C30.1 35.4 32.8 35.2 35 34";

export function WeComLogoIcon(props: SVGProps<SVGSVGElement>) {
  return createElement(
    "svg",
    { viewBox: "-1.2 -1.2 26.4 26.4", fill: "none", ...props },
    createElement("path", { fill: "currentColor", d: wecomOutlinePath }),
  );
}

export function WeComLogoFilledIcon(props: SVGProps<SVGSVGElement>) {
  return createElement(
    "svg",
    { viewBox: "-0.6 -0.6 25.2 25.2", fill: "none", ...props },
    createElement("path", { fill: "currentColor", d: wecomFilledPath }),
  );
}

export function DingTalkLogoIcon(props: SVGProps<SVGSVGElement>) {
  return createElement(
    "svg",
    { viewBox: "2.5 2.5 43 43", fill: "none", ...props },
    createElement("path", {
      fill: "none",
      stroke: "currentColor",
      strokeLinecap: "round",
      strokeLinejoin: "round",
      strokeWidth: 2.9,
      d: dingtalkOutlinePath,
    }),
  );
}

export function DingTalkLogoFilledIcon(props: SVGProps<SVGSVGElement>) {
  return createElement(
    "svg",
    { viewBox: "48 48 928 928", fill: "none", ...props },
    createElement("path", { fill: "currentColor", d: dingtalkFilledPath }),
  );
}

export function FeishuLogoIcon(props: SVGProps<SVGSVGElement>) {
  return createElement(
    "svg",
    { viewBox: "1 2 46 44", fill: "none", ...props },
    createElement("path", {
      stroke: "currentColor",
      strokeLinecap: "round",
      strokeLinejoin: "round",
      strokeWidth: 3.1,
      d: feishuBodyPath,
    }),
    createElement("path", {
      stroke: "currentColor",
      strokeLinecap: "round",
      strokeLinejoin: "round",
      strokeWidth: 3.1,
      d: feishuRibCurvePath,
    }),
    createElement("path", {
      stroke: "currentColor",
      strokeLinecap: "round",
      strokeLinejoin: "round",
      strokeWidth: 3.1,
      d: feishuWingPath,
    }),
  );
}

export function FeishuLogoFilledIcon(props: SVGProps<SVGSVGElement>) {
  return createElement(
    "svg",
    { viewBox: "1 2 46 44", fill: "none", ...props },
    createElement("path", {
      stroke: "currentColor",
      strokeLinecap: "round",
      strokeLinejoin: "round",
      strokeWidth: 4.2,
      d: feishuBodyPath,
    }),
    createElement("path", {
      stroke: "currentColor",
      strokeLinecap: "round",
      strokeLinejoin: "round",
      strokeWidth: 4.2,
      d: feishuRibCurvePath,
    }),
    createElement("path", {
      stroke: "currentColor",
      strokeLinecap: "round",
      strokeLinejoin: "round",
      strokeWidth: 4.2,
      d: feishuWingPath,
    }),
  );
}

export function WebhookLogoIcon(props: SVGProps<SVGSVGElement>) {
  return createElement(
    "svg",
    { viewBox: "0 0 24 24", fill: "none", ...props },
    createElement(
      "g",
      {
        fill: "none",
        stroke: "currentColor",
        strokeLinecap: "round",
        strokeLinejoin: "round",
        strokeWidth: 1.5,
      },
      createElement("path", { d: "M4.876 13.61A4 4 0 1 0 11 17h6" }),
      createElement("path", { d: "M15.066 20.502A4 4 0 1 0 17 13c-.706 0-1.424.179-2 .5L12 8" }),
      createElement("path", { d: "M16 8a4 4 0 1 0-8 0c0 1.506.77 2.818 2 3.5L7 17" }),
    ),
  );
}

export function WebhookLogoFilledIcon(props: SVGProps<SVGSVGElement>) {
  return createElement(
    "svg",
    { viewBox: "0 0 24 24", fill: "none", ...props },
    createElement(
      "g",
      {
        fill: "none",
        stroke: "currentColor",
        strokeLinecap: "round",
        strokeLinejoin: "round",
        strokeWidth: 2.1,
      },
      createElement("path", { d: "M4.876 13.61A4 4 0 1 0 11 17h6" }),
      createElement("path", { d: "M15.066 20.502A4 4 0 1 0 17 13c-.706 0-1.424.179-2 .5L12 8" }),
      createElement("path", { d: "M16 8a4 4 0 1 0-8 0c0 1.506.77 2.818 2 3.5L7 17" }),
    ),
  );
}

export function inferServiceChannelKind(channelId: string): "wecom" | "feishu" | "dingtalk" | "webhook" | "webchat" | null {
  if (channelId.startsWith("EXT-WECOM-")) return "wecom";
  if (channelId.startsWith("EXT-FEISHU-")) return "feishu";
  if (channelId.startsWith("EXT-DINGTALK-")) return "dingtalk";
  if (channelId.startsWith("EXT-")) return "webhook";
  if (channelId.startsWith("WEB-")) return "webchat";
  return null;
}

export function channelKindIcon(kind: string, filled = false): IconType {
  switch (kind) {
    case "all":
      return Squares2X2Icon;
    case "wecom":
      return filled ? WeComLogoFilledIcon : WeComLogoIcon;
    case "feishu":
      return filled ? FeishuLogoFilledIcon : FeishuLogoIcon;
    case "dingtalk":
      return filled ? DingTalkLogoFilledIcon : DingTalkLogoIcon;
    case "webhook":
      return filled ? WebhookLogoFilledIcon : WebhookLogoIcon;
    case "webchat":
      return filled ? ChatBubbleLeftRightSolidIcon : ChatBubbleLeftRightIcon;
    case "voice":
      return filled ? MicrophoneSolidIcon : MicrophoneIcon;
    case "messages":
      return HashtagIcon;
    default:
      return ChatBubbleOvalLeftEllipsisIcon;
  }
}

export function sidebarGroupIcon(
  groupName: string,
  items: ReadonlyArray<{ id: string }>,
  collapsed: boolean,
): IconType {
  let detected: string | null = null;
  for (const item of items) {
    const kind = inferServiceChannelKind(item.id);
    if (!kind) {
      detected = null;
      break;
    }
    if (detected === null) {
      detected = kind;
    } else if (detected !== kind) {
      detected = null;
      break;
    }
  }
  if (detected) return channelKindIcon(detected, false);

  const trimmed = groupName.trim();
  if (trimmed === t("WeCom") || trimmed.toLowerCase() === "wecom") return WeComLogoIcon;
  if (trimmed === t("Feishu") || trimmed.toLowerCase() === "feishu") return FeishuLogoIcon;
  if (trimmed === t("DingTalk") || trimmed.toLowerCase() === "dingtalk") return DingTalkLogoIcon;
  if (
    trimmed === t("Online customer service") ||
    trimmed === t("Webchat") ||
    trimmed.toLowerCase() === "webchat"
  ) {
    return ChatBubbleLeftRightIcon;
  }
  if (
    trimmed === t("External messages") ||
    trimmed === t("Generic webhook") ||
    trimmed.toLowerCase() === "webhook"
  ) {
    return WebhookLogoIcon;
  }
  return collapsed ? FolderIcon : FolderOpenIcon;
}

export function channelItemIcon(
  channelId: string,
  channelKind?: string,
  options?: { insideGroup?: boolean; selected?: boolean },
): IconType {
  const filled = Boolean(options?.selected);
  const serviceKind = inferServiceChannelKind(channelId);
  if (serviceKind) {
    if (options?.insideGroup) {
      return filled ? ChatBubbleOvalLeftEllipsisSolidIcon : ChatBubbleOvalLeftEllipsisIcon;
    }
    return channelKindIcon(serviceKind, filled);
  }
  if (channelKind === "direct") {
    return channelId.startsWith("GDM-") ? UsersIcon : UserIcon;
  }
  if (channelKind === "private") {
    return filled ? LockClosedSolidIcon : LockClosedIcon;
  }
  return HashtagIcon;
}
