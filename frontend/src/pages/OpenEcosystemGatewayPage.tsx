import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutHeader, LayoutPanel, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Token } from "@astryxdesign/core/Token";
import { useEffect, useMemo, useState } from "react";
import {
  callMcpTool,
  fetchOpenApiSpec,
  listMcpTools,
  type McpTool,
  type OpenApiDocument,
  reasonOf,
  useSession,
} from "../host";
import { t } from "../i18n";
import { openSettingsPanel } from "../shell/MemberMenu";
import { PageTitle, useGutter } from "./frame";

export function OpenEcosystemGatewayPage() {
  const gutter = useGutter();
  const session = useSession();
  const [tab, setTab] = useState<"mcp" | "connect" | "openapi">("mcp");
  const [tools, setTools] = useState<McpTool[]>([]);
  const [loadingTools, setLoadingTools] = useState(true);
  const [toolError, setToolError] = useState("");
  const [search, setSearch] = useState("");
  const [selectedName, setSelectedName] = useState("");
  const [argValues, setArgValues] = useState<Record<string, string>>({});
  const [rawArgs, setRawArgs] = useState("{}");
  const [running, setRunning] = useState(false);
  const [callResult, setCallResult] = useState("");

  const [openapi, setOpenapi] = useState<OpenApiDocument | null>(null);
  const [apiSearch, setApiSearch] = useState("");

  useEffect(() => {
    setLoadingTools(true);
    listMcpTools()
      .then((items) => {
        setTools(items);
        if (items[0]) setSelectedName(items[0].name);
      })
      .catch((problem) => setToolError(reasonOf(problem)))
      .finally(() => setLoadingTools(false));
  }, []);

  useEffect(() => {
    if (tab !== "openapi" || openapi) return;
    void fetchOpenApiSpec().then(setOpenapi).catch(() => undefined);
  }, [tab, openapi]);

  const filteredTools = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return tools;
    return tools.filter((tool) => tool.name.toLowerCase().includes(q) || (tool.description ?? "").toLowerCase().includes(q));
  }, [tools, search]);

  const activeTool = useMemo(
    () => tools.find((tool) => tool.name === selectedName) ?? filteredTools[0],
    [tools, selectedName, filteredTools],
  );

  const activeProps = useMemo(() => Object.entries(activeTool?.inputSchema?.properties ?? {}), [activeTool]);

  const handleInvoke = async () => {
    if (!activeTool || running) return;
    setRunning(true);
    setCallResult("");
    try {
      let args: Record<string, unknown> = {};
      if (activeProps.length > 0) {
        for (const [k, schema] of activeProps) {
          const raw = argValues[k];
          if (raw === undefined || raw === "") continue;
          if (schema.type === "number" || schema.type === "integer") args[k] = Number(raw);
          else if (schema.type === "boolean") args[k] = raw === "true";
          else if (schema.type === "object" || schema.type === "array") args[k] = JSON.parse(raw);
          else args[k] = raw;
        }
      } else if (rawArgs.trim()) {
        args = JSON.parse(rawArgs) as Record<string, unknown>;
      }
      const out = await callMcpTool(activeTool.name, args);
      setCallResult(JSON.stringify(out, null, 2));
    } catch (problem) {
      setCallResult(reasonOf(problem));
    } finally {
      setRunning(false);
    }
  };

  const origin = typeof window !== "undefined" ? window.location.origin : "";
  const tenant = session?.tenant || "acceptance";
  const mcpConfig = JSON.stringify(
    {
      mcpServers: {
        xirang: {
          url: `${origin}/mcp`,
          headers: {
            Authorization: "Bearer YOUR_PERSONAL_TOKEN",
            "X-Platform-Tenant": tenant,
          },
        },
      },
    },
    null,
    2,
  );

  const apiRoutes = useMemo(() => {
    const out: { method: string; path: string; summary: string }[] = [];
    for (const [p, methods] of Object.entries(openapi?.paths ?? {})) {
      for (const [m, info] of Object.entries(methods ?? {})) {
        out.push({ method: m.toUpperCase(), path: p, summary: info.summary ?? "" });
      }
    }
    const q = apiSearch.trim().toLowerCase();
    return q ? out.filter((r) => r.path.toLowerCase().includes(q) || r.summary.toLowerCase().includes(q)) : out;
  }, [openapi, apiSearch]);

  return (
    <Layout
      height="fill"
      header={
        <LayoutHeader padding={gutter} hasDivider>
          <VStack gap={3}>
            <PageTitle
              title={t("MCP & OpenAPI gateway")}
              actions={
                <Button
                  label={t("Issue personal token")}
                  variant="secondary"
                  size="sm"
                  onClick={() => openSettingsPanel("tokens")}
                />
              }
            >
              <Text type="body" color="secondary">
                {t("Expose your authorized ontology, actions and queries to external AI agents via Model Context Protocol (/mcp) and OpenAPI 3.1 (/v1/openapi.json).")}
              </Text>
            </PageTitle>
            <HStack gap={2} vAlign="center">
              <SegmentedControl size="sm" label={t("Gateway surface")} value={tab} onChange={(next) => setTab(next as "mcp" | "connect" | "openapi")}>
                <SegmentedControlItem value="mcp" label={`${t("MCP live tools")} (${tools.length})`} />
                <SegmentedControlItem value="connect" label={t("Claude & Cursor setup")} />
                <SegmentedControlItem value="openapi" label={t("OpenAPI 3.1 catalog")} />
              </SegmentedControl>
              <StackItem size="fill" />
            </HStack>
          </VStack>
        </LayoutHeader>
      }
      start={
        tab === "mcp" ? (
          <LayoutPanel width={320} hasDivider padding={3}>
            <VStack gap={3}>
              <TextInput label={t("Search tools")} isLabelHidden value={search} onChange={setSearch} placeholder={t("Search MCP tools…")} />
              {loadingTools && <Skeleton height={160} />}
              {!loadingTools && (
                <List density="compact" aria-label={t("MCP live tools")}>
                  {filteredTools.map((tool) => (
                    <ListItem
                      key={tool.name}
                      label={tool.name}
                      description={tool.description}
                      isSelected={activeTool?.name === tool.name}
                      onClick={() => {
                        setSelectedName(tool.name);
                        setArgValues({});
                        setCallResult("");
                      }}
                    />
                  ))}
                </List>
              )}
            </VStack>
          </LayoutPanel>
        ) : undefined
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {tab === "mcp" && (
            <VStack gap={4}>
              {toolError && <Banner status="error" title={t("MCP catalog unavailable")} description={toolError} />}
              {!activeTool && !loadingTools && (
                <EmptyState headingLevel={2} title={t("No matching MCP tools")} description={t("Adjust your search filter or check your role permissions.")} />
              )}
              {activeTool && (
                <Card padding={4}>
                  <VStack gap={4}>
                    <VStack gap={1}>
                      <HStack gap={2} vAlign="center">
                        <Heading level={3}>{activeTool.name}</Heading>
                        <Token label={t("JSON-RPC 2.0")} color="blue" size="sm" />
                      </HStack>
                      {activeTool.description && <Text type="body" color="secondary">{activeTool.description}</Text>}
                    </VStack>
                    {activeProps.length > 0 ? (
                      <FormLayout>
                        {activeProps.map(([key, prop]) => (
                          <TextInput
                            key={key}
                            label={key}
                            description={prop.description}
                            isRequired={activeTool.inputSchema?.required?.includes(key)}
                            value={argValues[key] ?? ""}
                            onChange={(val) => setArgValues((prev) => ({ ...prev, [key]: val }))}
                          />
                        ))}
                      </FormLayout>
                    ) : (
                      <TextArea label={t("Arguments (JSON)")} rows={3} value={rawArgs} onChange={setRawArgs} />
                    )}
                    <HStack justify="end">
                      <Button label={t("Run MCP tool")} variant="primary" isLoading={running} onClick={() => void handleInvoke()} />
                    </HStack>
                    {callResult && <CodeBlock code={callResult} language="json" title={t("Execution result")} hasCopyButton />}
                  </VStack>
                </Card>
              )}
            </VStack>
          )}

          {tab === "connect" && (
            <Card padding={4}>
              <VStack gap={3}>
                <Heading level={3}>{t("Connect Claude Desktop, Cursor or external MCP clients")}</Heading>
                <Text type="supporting" color="secondary">
                  {t("Issue a personal token with bounded permissions, then paste this configuration into your MCP client.")}
                </Text>
                <CodeBlock code={mcpConfig} language="json" title={t("mcp.json")} hasCopyButton />
              </VStack>
            </Card>
          )}

          {tab === "openapi" && (
            <VStack gap={4}>
              <HStack gap={2} vAlign="center">
                <TextInput label={t("Search endpoints")} isLabelHidden value={apiSearch} onChange={setApiSearch} placeholder={t("Filter OpenAPI paths…")} />
                <Token label={`OpenAPI ${openapi?.openapi ?? "3.1.0"}`} color="green" size="sm" />
                <Token label={`${apiRoutes.length} ${t("Routes")}`} color="gray" size="sm" />
              </HStack>
              <Card padding={0}>
                <List hasDividers aria-label={t("OpenAPI 3.1 catalog")}>
                  {apiRoutes.slice(0, 120).map((route) => (
                    <ListItem
                      key={`${route.method} ${route.path}`}
                      label={`${route.method} ${route.path}`}
                      description={route.summary}
                      endContent={<Token label={route.method} color={route.method === "GET" ? "blue" : "purple"} size="sm" />}
                    />
                  ))}
                </List>
              </Card>
            </VStack>
          )}
        </LayoutContent>
      }
    />
  );
}
