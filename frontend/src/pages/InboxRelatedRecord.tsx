import { Button } from "@astryxdesign/core/Button";
import { Text } from "@astryxdesign/core/Text";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import { useRecordHref } from "../recordRoutes";
import { ReferenceValue } from "../semantic";

export function RelatedRecord({ reference, withheld }: { reference: string; withheld?: boolean }) {
  const [type, id] = reference.split("/");
  const href = useRecordHref();
  const types = useRead<Api.EntityInfo[]>("/v1/entities");
  const entity = types.status === "ready" ? types.data.find((candidate) => candidate.type === type) : undefined;
  const record = useRead<Api.RecordView>(entity && id && !withheld && type !== "monitoring.alert" ? `/v1/records/${encodeURIComponent(type)}/${encodeURIComponent(id)}` : null);
  if (type === "monitoring.alert") return <Button label={t("Alerts")} variant="ghost" href="/operations/alerts" />;
  if (withheld || !entity) return <Text color="secondary">{t("Restricted item")}</Text>;
  const values = record.status === "ready" ? record.data.values : undefined;
  const name = entity?.display && values?.[entity.display] != null ? String(values[entity.display]) : id;
  if (record.status !== "ready") return <Text type="body">{id}</Text>;
  return <ReferenceValue type={type} id={id} name={name} href={href(type, id)} />;
}
