import { ScaleIcon } from "@heroicons/react/24/outline";
import { Button } from "@astryxdesign/core/Button";
import { SettingsRow } from "../../pages/SettingsRows";
import { VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import { Thumbnail } from "@astryxdesign/core/Thumbnail";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../../host";
import { pairInstrument, useAssignments } from "../../host/field";
import { t } from "../../i18n";
import { qrDataUri } from "../../pages/qr";

const styles = stylex.create({ qr: { width: 160 } });

export function FieldPanel() {
  const me = useRead<Api.MeView>("/v1/me");
  const actions = useRead<Api.Action[]>("/v1/actions");
  const member = (role: string) => me.status === "ready" && (me.data.profile.roles?.field === role || me.data.profile.grants?.some(g => g.app === "field" && g.role === role)) ? me.data.principalId : undefined;
  const meter = member("meter");
  const actuator = member("actuator");
  const bindings = useAssignments(meter);
  const endpoints = useAssignments(actuator, true);
  const tokens = useRead<Api.TokenView[]>("/v1/tokens");
  const revoke = actions.status === "ready" && actions.data.find(a => a.schema === "platform.token.revoke");
  const issue = actions.status === "ready" && actions.data.find(a => a.schema === "platform.token.issue");
  const [selected, select] = useState("");
  const [code, show] = useState("");
  const [busy, wait] = useState(false);
  const [problem, report] = useState("");
  const options = [
    ...(bindings.status === "ready" ? bindings.data.records.map(b => ({ value: b.id, label: [b.station, b.source, b.id].join(" · ") })) : []),
    ...(endpoints.status === "ready" ? endpoints.data.records.map(b => ({ value: "endpoint:" + b.id, label: [b.station, b.device, b.capability].join(" · ") })) : []),
  ];
  const binding = selected || options[0]?.value;
  const refusal = [me, actions, bindings, endpoints].flatMap(r => r.status === "error" || r.status === "refused" ? [r.reason] : [])[0];

  async function pair() {
    if (!issue || !binding) return;
    wait(true);
    report("");
    try {
      show((await pairInstrument(issue, binding)).code);
    } catch (error) {
      report(reasonOf(error));
    } finally {
      wait(false);
      reread();
    }
  }

  const status = refusal || (me.status === "loading" || meter && bindings.status === "loading" || actuator && endpoints.status === "loading" ? t("Loading…") : !options.length ? t("No verified instruments assigned to you.") : "");
  return (
    <VStack gap={3}>
      {code && <>
        <Thumbnail src={qrDataUri(code)} alt={t("Pairing code")} label={t("Pairing code")} xstyle={styles.qr} />
        <Text type="body">{code}</Text>
        <Text type="supporting">{t("Scan or enter this code on the device within 3 minutes. It works once.")}</Text>
      </>}
      {!code && status && <Text type="body">{status}</Text>}
      {!code && !status && <>
        <Selector label={t("Instrument assignment")} value={binding} options={options} onChange={select} isDisabled={busy} />
        <Text type="supporting" color="secondary">{t(binding?.startsWith("endpoint:") ? "Local scans can request one operation, report the outcome and confirm physical receipt." : "This device can submit measurements, report incidents and confirm when its connection recovers.")}</Text>
        <Button label={t("Generate pairing code")} variant="primary" onClick={() => void pair()} isLoading={busy} isDisabled={!issue || !binding} />
      </>}
      {tokens.status === "ready" && revoke && tokens.data.filter(token => token.scopes[1]?.startsWith("field.binding:") || token.scopes[1]?.startsWith("field.endpoint:")).map(token =>
        <SettingsRow icon={ScaleIcon} key={token.id} title={token.label} description={token.issued}
          control={<Button label={t("Revoke")} isDisabled={busy} variant="secondary" onClick={() => {
            wait(true);
            send(revoke, token.id, {}).then(() => { show(""); reread(); }, error => report(reasonOf(error))).finally(() => wait(false));
          }} />} />)}
      {problem && <Text type="body">{problem}</Text>}
    </VStack>
  );
}
