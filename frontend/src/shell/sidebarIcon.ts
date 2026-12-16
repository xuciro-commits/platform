import { createElement, type SVGProps } from "react";

export function SidebarPanelIcon(props: SVGProps<SVGSVGElement>) {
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
      createElement("rect", { x: 3, y: 4.5, width: 18, height: 15, rx: 2.5 }),
      createElement("path", { d: "M9 4.5v15" }),
    ),
  );
}

export function ResizeGripIcon(props: SVGProps<SVGSVGElement>) {
  return createElement(
    "svg",
    { viewBox: "0 0 20 20", fill: "none", ...props },
    createElement(
      "g",
      {
        fill: "none",
        stroke: "currentColor",
        strokeLinecap: "round",
        strokeLinejoin: "round",
        strokeWidth: 1.5,
      },
      createElement("path", { d: "M10 4.5v11", strokeOpacity: 0.45 }),
      createElement("path", { d: "M6.75 7.5 4.25 10l2.5 2.5" }),
      createElement("path", { d: "M13.25 7.5 15.75 10l-2.5 2.5" }),
    ),
  );
}
