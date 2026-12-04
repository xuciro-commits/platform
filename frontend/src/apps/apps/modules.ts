import { Button } from "@astryxdesign/core/Button";
import { createElement } from "react";
import { t } from "../../i18n";
import { resourceList } from "../../pages/ResourceList";

export default resourceList({
  kind: "app",
  title: "Modules",
  about: "A module is a set of pages that business users open as an application.",
  emptyActions: createElement(Button, { label: t("Open projects"), variant: "primary", href: "/home/projects" }),
});
