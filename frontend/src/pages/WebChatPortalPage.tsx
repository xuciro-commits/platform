import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { ChatComposer, ChatLayout, ChatMessage, ChatMessageBubble, ChatMessageList } from "@astryxdesign/core/Chat";
import { Divider } from "@astryxdesign/core/Divider";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, Layout, LayoutContent, LayoutHeader, VStack } from "@astryxdesign/core/Layout";
import { Markdown } from "@astryxdesign/core/Markdown";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Token } from "@astryxdesign/core/Token";
import {
  ArrowTopRightOnSquareIcon,
  ChatBubbleLeftRightIcon,
  CheckCircleIcon,
  SparklesIcon,
  UserIcon,
} from "@heroicons/react/24/outline";
import { useEffect, useState } from "react";
import {
  closeWebChatSession,
  postWebChatMessage,
  readStoredWebChat,
  reasonOf,
  saveStoredWebChat,
  startWebChatSession,
  useSession,
  useWebChatStream,
  webChatAttachmentPath,
} from "../host";
import { t } from "../i18n";
import { navigate, useSearch } from "../router";
import { TemporalValue } from "../semantic";
import { AttachmentGallery } from "./AttachmentGallery";

export function WebChatPortalPage() {
  const workspaceSession = useSession();
  const search = useSearch();
  const tenantParam = new URLSearchParams(search).get("tenant") ?? workspaceSession?.tenant ?? "";

  const [creds, setCreds] = useState(() => readStoredWebChat());
  const [visitorName, setVisitorName] = useState("");
  const [organization, setOrganization] = useState("");
  const [contact, setContact] = useState("");
  const [initialQuestion, setInitialQuestion] = useState("");
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const stream = useWebChatStream(creds?.sessionId ?? null, creds?.visitorToken ?? null, creds?.tenant || tenantParam);
  const activeSession = stream.session;

  useEffect(() => {
    if (stream.status === "unavailable" && creds) {
      setCreds(null);
    }
  }, [creds, stream.status]);

  const prefillSampleCustomer = () => {
    setVisitorName(t("Sample visitor name"));
    setOrganization(t("Sample visitor company"));
    setContact("13800138001");
    setInitialQuestion(t("Sample visitor question"));
  };

  const handleStart = async () => {
    if (!visitorName.trim() || busy) return;
    setBusy(true);
    setFailure("");
    try {
      const created = await startWebChatSession({
        tenant: tenantParam || undefined,
        visitorName: visitorName.trim(),
        organization: organization.trim() || undefined,
        contact: contact.trim() || undefined,
        initialMessage: initialQuestion.trim() || undefined,
      });
      if (created.sessionId && created.visitorToken) {
        setCreds({
          tenant: created.tenant,
          sessionId: created.sessionId,
          visitorToken: created.visitorToken,
        });
        stream.setSession(created);
      }
      setInitialQuestion("");
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const handleSend = async (body: string) => {
    const clean = body.trim();
    if (!clean || !creds || busy || activeSession?.closed) return;
    setBusy(true);
    setFailure("");
    setDraft("");
    try {
      const updated = await postWebChatMessage(
        creds.sessionId,
        creds.visitorToken,
        { body: clean },
        creds.tenant || tenantParam,
      );
      stream.setSession({ ...updated, visitorToken: creds.visitorToken });
    } catch (problem) {
      setDraft(body);
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const handleRequestHuman = async () => {
    if (!creds || busy || activeSession?.closed) return;
    setBusy(true);
    setFailure("");
    try {
      const updated = await postWebChatMessage(
        creds.sessionId,
        creds.visitorToken,
        { requestHuman: true },
        creds.tenant || tenantParam,
      );
      stream.setSession({ ...updated, visitorToken: creds.visitorToken });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const handleEndChat = async () => {
    if (!creds || busy || activeSession?.closed) return;
    setBusy(true);
    setFailure("");
    try {
      const updated = await closeWebChatSession(
        creds.sessionId,
        creds.visitorToken,
        creds.tenant || tenantParam,
      );
      stream.setSession({ ...updated, visitorToken: creds.visitorToken });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const resetSession = () => {
    saveStoredWebChat(null);
    setCreds(null);
    stream.setSession(null);
    setFailure("");
  };

  const isClosed = Boolean(activeSession?.closed);
  const controller = activeSession?.controller ?? "ai";
  const statusBadge = isClosed ? (
    <Token size="sm" label={t("Conversation ended")} />
  ) : controller === "human" ? (
    <Token
      size="sm"
      color="green"
      label={
        activeSession?.agentName
          ? t("{name} · Human specialist").replace("{name}", activeSession.agentName)
          : t("Human specialist online")
      }
    />
  ) : controller === "handoff" ? (
    <Token size="sm" color="red" label={t("Connecting human specialist…")} />
  ) : (
    <Token size="sm" color="blue" label={t("AI assistant online")} />
  );

  return (
    <Layout
      height="fill"
      padding={4}
      contentWidth={820}
      header={
        <LayoutHeader>
          <HStack paddingBlock={2} gap={2} vAlign="center" hAlign="between" wrap="wrap">
            <HStack gap={2} vAlign="center" wrap="wrap">
              <Icon icon={ChatBubbleLeftRightIcon} size="md" />
              <Text as="h1" size="lg" weight="semibold">{t("Online customer service")}</Text>
              {creds && statusBadge}
            </HStack>
            <HStack gap={2} vAlign="center" wrap="wrap">
              {creds && !isClosed && controller === "ai" && (
                <Button
                  size="sm"
                  variant="secondary"
                  icon={<Icon icon={UserIcon} size="sm" />}
                  label={t("Talk to human")}
                  isLoading={busy}
                  onClick={() => void handleRequestHuman()}
                />
              )}
              {creds && !isClosed && (
                <Button
                  size="sm"
                  variant="secondary"
                  icon={<Icon icon={CheckCircleIcon} size="sm" />}
                  label={t("End chat")}
                  isLoading={busy}
                  onClick={() => void handleEndChat()}
                />
              )}
              {creds && workspaceSession?.tenant && (
                <Button
                  size="sm"
                  variant="secondary"
                  icon={<Icon icon={ArrowTopRightOnSquareIcon} size="sm" />}
                  label={t("Open in workspace Messages")}
                  onClick={() => void navigate(`/messages/channels?channel=${encodeURIComponent(creds.sessionId)}`)}
                />
              )}
              {creds && (
                <Button
                  size="sm"
                  variant={isClosed ? "primary" : "ghost"}
                  label={t("New inquiry")}
                  onClick={resetSession}
                />
              )}
            </HStack>
          </HStack>
          <Divider />
        </LayoutHeader>
      }
      content={
        <LayoutContent isScrollable={!creds}>
          {!creds ? (
            <VStack gap={4} paddingBlock={4}>
              <Card padding={4}>
                <VStack gap={3}>
                  <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
                    <VStack gap={0.5}>
                      <Text size="lg" weight="semibold">{t("Start a live support conversation")}</Text>
                      <Text type="supporting" color="secondary">
                        {t("Connected directly to the unified Conversation Runtime with instant AI answers and seamless human specialist takeover.")}
                      </Text>
                    </VStack>
                    <Button
                      size="sm"
                      variant="secondary"
                      icon={<Icon icon={SparklesIcon} size="sm" />}
                      label={t("Prefill demo customer")}
                      onClick={prefillSampleCustomer}
                    />
                  </HStack>

                  {failure && <Banner status="error" title={t("Not done")} description={failure} />}

                  <TextInput
                    label={t("Your name")}
                    placeholder={t("Enter your name")}
                    value={visitorName}
                    onChange={setVisitorName}
                    isRequired
                  />
                  <TextInput
                    label={t("Company or organization")}
                    placeholder={t("Optional company name for instant account lookup")}
                    value={organization}
                    onChange={setOrganization}
                  />
                  <TextInput
                    label={t("Contact number or email")}
                    placeholder={t("Optional mobile number or email")}
                    value={contact}
                    onChange={setContact}
                  />
                  <TextArea
                    label={t("How can we help?")}
                    placeholder={t("Ask about orders, quotations, warranty status, or support requests…")}
                    value={initialQuestion}
                    onChange={setInitialQuestion}
                  />
                  <HStack hAlign="end" gap={2}>
                    {workspaceSession?.tenant && (
                      <Button
                        variant="ghost"
                        label={t("Back to workspace")}
                        onClick={() => void navigate("/messages/channels")}
                      />
                    )}
                    <Button
                      variant="primary"
                      label={t("Start live chat")}
                      isLoading={busy}
                      isDisabled={!visitorName.trim()}
                      onClick={() => void handleStart()}
                    />
                  </HStack>
                </VStack>
              </Card>
            </VStack>
          ) : (
            <VStack height="100%" gap={2}>
              {failure && <Banner status="error" title={t("Not done")} description={failure} />}
              {!isClosed && controller === "handoff" && (
                <Banner
                  status="info"
                  title={t("Connecting human specialist…")}
                  description={t("Your conversation history and account context have been prepared for our specialist.")}
                />
              )}
              {isClosed && (
                <Banner
                  status="success"
                  title={t("AI service summary")}
                  description={activeSession?.summary || t("This conversation has ended. Start a new inquiry anytime if you need further assistance.")}
                />
              )}
              <ChatLayout
                composer={
                  <ChatComposer
                    placeholder={isClosed ? t("Conversation ended") : t("Type your message…")}
                    value={draft}
                    onChange={setDraft}
                    isDisabled={busy || isClosed}
                    onSubmit={(val) => void handleSend(val)}
                  />
                }
              >
                <ChatMessageList>
                  {(activeSession?.messages ?? []).map((msg) => {
                    const isVisitor = msg.role === "customer";
                    const msgAttachments = (msg.attachments ?? [])
                      .filter((att) => Boolean(att.hash))
                      .map((att, idx) => ({
                        id: att.id || att.hash || `${msg.id}-${idx}`,
                        path: webChatAttachmentPath(
                          creds.sessionId,
                          att.hash!,
                          creds.visitorToken,
                          creds.tenant || tenantParam || undefined,
                        ),
                        name: att.name,
                        contentType: att.mime,
                        size: att.size,
                      }));
                    return (
                      <ChatMessage key={msg.id} sender={isVisitor ? "user" : "assistant"}>
                        <VStack gap={1}>
                          <HStack gap={1.5} vAlign="center">
                            <Text type="supporting" weight="medium">{msg.speaker}</Text>
                            {msg.role === "ai" && <Token size="sm" color="purple" label={t("AI")} />}
                            {msg.role === "human" && <Token size="sm" color="green" label={t("Specialist")} />}
                            <TemporalValue value={msg.at} kind="datetime" mode="relative" size="xs" surface="inline" />
                          </HStack>
                          {isVisitor ? (
                            <ChatMessageBubble>{msg.body}</ChatMessageBubble>
                          ) : (
                            <Card padding={3}>
                              <VStack gap={2}>
                                {msg.body && <Markdown density="compact">{msg.body}</Markdown>}
                                {msgAttachments.length > 0 && (
                                  <AttachmentGallery items={msgAttachments} scale="md" onFailure={setFailure} />
                                )}
                              </VStack>
                            </Card>
                          )}
                        </VStack>
                      </ChatMessage>
                    );
                  })}
                </ChatMessageList>
              </ChatLayout>
            </VStack>
          )}
        </LayoutContent>
      }
    />
  );
}
