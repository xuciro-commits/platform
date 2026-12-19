import type { KeyboardEvent as ReactKeyboardEvent } from "react";
import type { PublicPortalNavItem } from "../host";

type ParsedNavEntry = {
  title: string;
  description?: string;
  href: string;
  featured: boolean;
};

export type ParsedNavGroup = {
  kind: "group";
  label: string;
  items: ParsedNavEntry[];
  featured?: ParsedNavEntry;
};

export type ParsedNavDirect = {
  kind: "direct";
  label: string;
  href: string;
};

export type ParsedNavCta = {
  kind: "cta";
  label: string;
  href: string;
};

export type ParsedNavNode = ParsedNavGroup | ParsedNavDirect;

function splitTitleDesc(raw: string): { title: string; description?: string } {
  const sep = raw.indexOf(" — ");
  if (sep > 0) {
    return {
      title: raw.slice(0, sep).trim(),
      description: raw.slice(sep + 3).trim() || undefined,
    };
  }
  return { title: raw.trim() };
}

export function parsePortalNav(navItems: PublicPortalNavItem[] | undefined): {
  nodes: ParsedNavNode[];
  groups: ParsedNavGroup[];
  directs: ParsedNavDirect[];
  ctas: ParsedNavCta[];
} {
  const nodes: ParsedNavNode[] = [];
  const groupMap = new Map<string, ParsedNavGroup>();
  const directs: ParsedNavDirect[] = [];
  const ctas: ParsedNavCta[] = [];

  for (const item of navItems ?? []) {
    const slash = item.label.indexOf(" / ");
    if (slash > 0) {
      const groupName = item.label.slice(0, slash).trim();
      const rest = item.label.slice(slash + 3).trim();
      const { title, description } = splitTitleDesc(rest);
      let group = groupMap.get(groupName);
      if (!group) {
        group = { kind: "group", label: groupName, items: [] };
        groupMap.set(groupName, group);
        nodes.push(group);
      }
      const entry: ParsedNavEntry = {
        title,
        description,
        href: item.href,
        featured: item.kind === "action",
      };
      if (entry.featured && !group.featured) {
        group.featured = entry;
      } else {
        group.items.push(entry);
      }
    } else if (item.kind === "action" || item.kind === "cta") {
      ctas.push({ kind: "cta", label: item.label.trim(), href: item.href });
    } else {
      const direct: ParsedNavDirect = { kind: "direct", label: item.label.trim(), href: item.href };
      directs.push(direct);
      nodes.push(direct);
    }
  }

  return { nodes, groups: [...groupMap.values()], directs, ctas };
}

export function splitBrandHeading(rawTitle: string): { superheading?: string; heading: string } {
  const idx = rawTitle.indexOf(" · ");
  if (idx > 0) {
    return {
      superheading: rawTitle.slice(0, idx).trim(),
      heading: rawTitle.slice(idx + 3).trim(),
    };
  }
  return { heading: rawTitle };
}

export function splitTaglineAndNotice(rawTagline?: string): { summary?: string; notice?: string } {
  if (!rawTagline) return {};
  const lines = rawTagline.split("\n").map((line) => line.trim()).filter(Boolean);
  return {
    summary: lines[0],
    notice: lines.slice(1).join(" · ") || undefined,
  };
}

export function isNavActive(currentPath: string, href: string): boolean {
  if (href === "/" || href === "/welcome" || href === "/site/home") {
    return (
      currentPath === "/" ||
      currentPath === "/welcome" ||
      currentPath === "/site" ||
      currentPath === "/site/home" ||
      currentPath === "/welcome/home"
    );
  }
  if (href === "/site/solutions" && currentPath.startsWith("/site/package-")) {
    return true;
  }
  return currentPath === href || currentPath.startsWith(href + "/");
}

export function chapterEntriesOf(group: ParsedNavGroup): ParsedNavEntry[] {
  const seen = new Set(group.items.map((entry) => entry.href));
  const out = [...group.items];
  if (group.featured && !seen.has(group.featured.href) && !group.featured.href.startsWith("/docs")) {
    out.push(group.featured);
  }
  return out;
}

export function findActiveNavGroup(
  groups: ParsedNavGroup[],
  currentPath: string,
): ParsedNavGroup | undefined {
  for (const group of groups) {
    if (group.items.some((entry) => isNavActive(currentPath, entry.href))) {
      return group;
    }
  }
  for (const group of groups) {
    if (
      group.featured &&
      !group.featured.href.startsWith("/docs") &&
      isNavActive(currentPath, group.featured.href)
    ) {
      return group;
    }
  }
  return undefined;
}

export function splitPortalChips(raw?: string): string[] {
  if (!raw) return [];
  return raw
    .split(/·|；|;|\n/)
    .map((entry) => entry.trim())
    .filter(Boolean);
}

export function onActivateKey(action: () => void) {
  return (event: ReactKeyboardEvent<HTMLElement>) => {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      action();
    }
  };
}
