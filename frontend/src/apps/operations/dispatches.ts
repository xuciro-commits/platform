import { recordList } from "../../pages/RecordList";

export default recordList({
  type: "build.dispatch",
  title: "Device dispatches",
  about: "Ordered print queues, outbound equipment commands, delivery attempts and execution receipts across connected devices.",
  fields: ["device", "sequence", "title", "kind", "copies", "state", "receipt", "reason"],
});
