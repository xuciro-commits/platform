import { createElement } from "react";
import { ListenerWebhookPanel } from "../../pages/ListenerWebhookPanel";
import { recordList } from "../../pages/RecordList";

export default recordList({
  type: "build.listener",
  project: true,
  title: "Listeners",
  about: "A listener is an inbound webhook that delivers payloads to a source.",
  panels: [
    {
      value: "webhook",
      label: "Webhook URL",
      render: ({ id, values }) => createElement(ListenerWebhookPanel, { id, values }),
    },
  ],
});
