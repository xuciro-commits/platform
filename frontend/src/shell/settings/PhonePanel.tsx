import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { useToast } from "@astryxdesign/core/Toast";
import {
  ArrowPathIcon,
  DevicePhoneMobileIcon,
  PhoneIcon,
  QrCodeIcon,
  ShieldCheckIcon,
  TrashIcon,
} from "@heroicons/react/24/outline";
import { useState } from "react";
import { reasonOf, request, reread, useRead } from "../../host";
import { dateText, t } from "../../i18n";
import { controlWidth, SettingsCard, SettingsRow } from "../../pages/SettingsRows";

type DeviceStatus = {
  id?: string;
  tenant?: string;
  trunk: string;
  online: boolean;
  health: "online" | "offline" | "expired" | "auth_error" | string;
  expires?: string;
  lastRegisteredAt?: string;
  authFailures?: number;
  activeCalls: number;
  maxConcurrent: number;
};

type LineStatus = {
  id: string;
  tenant?: string;
  deviceId: string;
  number?: string;
  simSlot?: string;
  scope: "personal" | "shared";
  owner?: string;
  members?: string[];
  enabled: boolean;
  online: boolean;
  health: string;
  busy: boolean;
};

type MyPhoneView = {
  configured: boolean;
  preference: { mode: "auto" | "personal" | "shared" | "line"; lineId?: string };
  devices: DeviceStatus[];
  lines: LineStatus[];
};

type PairingSession = {
  code: string;
  server: string;
  transport: string;
  qrPayload: string;
  expiresAt: string;
};

type RotatedCredentials = {
  deviceId: string;
  sipUsername: string;
  sipPassword: string;
};

function healthLabel(health: string, busy?: boolean) {
  if (busy) return t("Busy");
  if (health === "online") return t("Online");
  if (health === "auth_error") return t("Credential issue");
  if (health === "expired") return t("Connection lost");
  return t("Offline");
}

function healthDescription(device: DeviceStatus) {
  const capacity = `${device.activeCalls}/${device.maxConcurrent}`;
  if (device.health === "auth_error") {
    return t("Phone authentication failed. Rotate credentials or pair this phone again.");
  }
  if (device.health === "expired") {
    return t("Heartbeat timed out. Check the phone app and background permissions.");
  }
  if (device.online) {
    return `${t("Active calls")}: ${capacity}`;
  }
  return t("Waiting for the phone to connect.");
}

export function PhonePanel() {
  const toast = useToast();
  const phone = useRead<MyPhoneView>("/v1/voice/my-phone");
  const [busy, setBusy] = useState("");
  const [pairing, setPairing] = useState<PairingSession | null>(null);
  const [rotated, setRotated] = useState<RotatedCredentials | null>(null);

  if (phone.status === "loading") {
    return (
      <SettingsCard title={t("My phone")}>
        <SettingsRow title={t("Loading phone status...")} icon={PhoneIcon} />
      </SettingsCard>
    );
  }

  if (phone.status === "error" || phone.status === "refused") {
    return <Banner status="error" title={t("Could not load phone status")} description={phone.reason} />;
  }

  const data = phone.data;
  if (!data.configured) {
    return (
      <VStack gap={4}>
        <Banner
          status="info"
          title={t("Voice gateway is not connected")}
          description={t("Ask an administrator to connect a voice gateway for this workspace before pairing your phone.")}
        />
      </VStack>
    );
  }

  const prefValue = data.preference.mode === "line" && data.preference.lineId
    ? `line:${data.preference.lineId}`
    : data.preference.mode || "auto";

  const prefOptions = [
    { value: "auto", label: t("Auto-select authorized line") },
    { value: "personal", label: t("My personal phone only") },
    { value: "shared", label: t("Company shared line only") },
    ...data.lines.map((line) => ({
      value: `line:${line.id}`,
      label: `${line.number || line.id} · ${line.scope === "personal" ? t("Personal line") : t("Company line")}`,
    })),
  ];

  const updatePreference = async (next: string) => {
    setBusy("pref");
    try {
      const body = next.startsWith("line:")
        ? { mode: "line", lineId: next.slice("line:".length) }
        : { mode: next };
      await request<MyPhoneView>("/v1/voice/my-phone/preference", { method: "PUT", body });
      reread();
      toast({ body: t("Default outbound line updated.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusy("");
    }
  };

  const startPairing = async () => {
    setBusy("pair");
    try {
      const session = await request<PairingSession>("/v1/voice/pairings", { method: "POST", body: { ttlSeconds: 300 } });
      setPairing(session);
      setRotated(null);
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusy("");
    }
  };

  const copyText = async (value: string, label: string) => {
    try {
      await navigator.clipboard.writeText(value);
      toast({ body: label });
    } catch {
      toast({ body: t("Could not copy to clipboard."), type: "error" });
    }
  };

  const rotateDevice = async (deviceId: string) => {
    setBusy(`rotate:${deviceId}`);
    try {
      const creds = await request<RotatedCredentials>(`/v1/voice/devices/${encodeURIComponent(deviceId)}/rotate`, { method: "POST", body: {} });
      setRotated(creds);
      reread();
      toast({ body: t("Device credentials rotated. Update your phone now.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusy("");
    }
  };

  const revokeDevice = async (deviceId: string) => {
    setBusy(`revoke:${deviceId}`);
    try {
      await request(`/v1/voice/devices/${encodeURIComponent(deviceId)}`, { method: "DELETE" });
      if (rotated?.deviceId === deviceId) setRotated(null);
      reread();
      toast({ body: t("Phone disconnected and credentials revoked.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusy("");
    }
  };

  const personalLines = data.lines.filter((line) => line.scope === "personal");
  const sharedLines = data.lines.filter((line) => line.scope === "shared");

  return (
    <VStack gap={5}>
      <SettingsCard title={t("Default outbound line")}>
        <SettingsRow
          title={t("Outbound strategy")}
          icon={PhoneIcon}
          description={t("Choose whether calls use your personal phone first, a company line, or one specific line.")}
          control={
            <Selector
              label={t("Outbound strategy")}
              isLabelHidden
              size="sm"
              width={controlWidth}
              value={prefValue}
              options={prefOptions}
              isDisabled={Boolean(busy)}
              onChange={(next) => void updatePreference(next)}
            />
          }
        />
      </SettingsCard>

      <SettingsCard title={t("Authorized lines")}>
        {data.lines.length === 0 ? (
          <SettingsRow
            title={t("No phone lines yet")}
            icon={PhoneIcon}
            description={t("Connect your Android phone below or ask an administrator to grant you a company line.")}
          />
        ) : (
          <>
            {personalLines.map((line) => (
              <SettingsRow
                key={line.id}
                title={line.number || line.id}
                icon={DevicePhoneMobileIcon}
                titleAccessory={<Token label={healthLabel(line.health, line.busy)} size="sm" />}
                description={line.simSlot ? `${t("Personal line")} · SIM ${line.simSlot}` : t("Personal line")}
              />
            ))}
            {sharedLines.map((line) => (
              <SettingsRow
                key={line.id}
                title={line.number || line.id}
                icon={PhoneIcon}
                titleAccessory={<Token label={healthLabel(line.health, line.busy)} size="sm" />}
                description={line.simSlot ? `${t("Company line")} · SIM ${line.simSlot}` : t("Company line")}
              />
            ))}
          </>
        )}
      </SettingsCard>

      <SettingsCard title={t("Connected phones")}>
        <SettingsRow
          title={t("Connect a phone")}
          icon={QrCodeIcon}
          description={t("Generate a single-use pairing code to connect your phone and confirm which SIM cards to share.")}
          control={
            <Button
              label={t("Connect phone")}
              variant="primary"
              size="sm"
              isLoading={busy === "pair"}
              isDisabled={Boolean(busy)}
              onClick={() => void startPairing()}
            />
          }
        />
        {pairing && (
          <SettingsRow
            title={`${t("One-time pairing code")}: ${pairing.code}`}
            icon={ShieldCheckIcon}
            description={`${t("Expires at")} ${dateText(pairing.expiresAt)} · ${t("Single use only")}`}
            control={
              <HStack gap={2}>
                <Button
                  label={t("Copy code")}
                  variant="secondary"
                  size="sm"
                  onClick={() => void copyText(pairing.code, t("Pairing code copied."))}
                />
                <Button
                  label={t("Copy QR payload")}
                  variant="ghost"
                  size="sm"
                  onClick={() => void copyText(pairing.qrPayload, t("Pairing payload copied."))}
                />
              </HStack>
            }
          />
        )}
        {rotated && (
          <SettingsRow
            title={t("New credentials issued once")}
            icon={ShieldCheckIcon}
            description={`${t("Device")}: ${rotated.deviceId}`}
            detail={
              <Text type="supporting" color="secondary" hasTabularNumbers>
                {`${rotated.sipUsername} / ${rotated.sipPassword}`}
              </Text>
            }
            control={
              <Button
                label={t("Copy secret")}
                variant="secondary"
                size="sm"
                onClick={() => void copyText(rotated.sipPassword, t("New credential copied."))}
              />
            }
          />
        )}
        {data.devices.map((device) => {
          const id = device.id || device.trunk;
          return (
            <SettingsRow
              key={id}
              title={id}
              icon={DevicePhoneMobileIcon}
              titleAccessory={<Token label={healthLabel(device.health, device.activeCalls >= device.maxConcurrent && device.maxConcurrent > 0)} size="sm" />}
              description={healthDescription(device)}
              control={
                device.id ? (
                  <HStack gap={2}>
                    <Button
                      label={t("Rotate")}
                      variant="secondary"
                      size="sm"
                      icon={<ArrowPathIcon width={14} height={14} />}
                      isLoading={busy === `rotate:${device.id}`}
                      isDisabled={Boolean(busy)}
                      onClick={() => void rotateDevice(device.id!)}
                    />
                    <Button
                      label={t("Disconnect")}
                      variant="destructive"
                      size="sm"
                      icon={<TrashIcon width={14} height={14} />}
                      isLoading={busy === `revoke:${device.id}`}
                      isDisabled={Boolean(busy)}
                      onClick={() => void revokeDevice(device.id!)}
                    />
                  </HStack>
                ) : undefined
              }
            />
          );
        })}
      </SettingsCard>
    </VStack>
  );
}
