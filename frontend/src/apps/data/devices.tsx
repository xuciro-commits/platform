import { DevicePairingPanel } from "../../pages/DeviceWidgets";
import { recordList } from "../../pages/RecordList";

export default recordList({
  type: "build.device",
  title: "Devices",
  about: "Shared IoT and physical endpoints connected to this workspace: metering terminals, standby printers, environmental or station sensors, and shopfloor actuators.",
  fields: ["title", "name", "category", "area", "protocol", "lastValue", "state"],
  panels: [
    {
      value: "pairing",
      label: "Pairing & diagnostics",
      render: ({ id, values }) => <DevicePairingPanel id={id} values={values} />,
    },
  ],
});
