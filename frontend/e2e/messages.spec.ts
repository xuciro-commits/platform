import { expect, test } from "@playwright/test";
import type { Api } from "../src/host";
import { open, signIn, submit } from "./support";

test.describe("messages · stage 10 object-centric communication gate", () => {
  test("channels, polls, heterogeneous object card redaction & inline transition, inline agent question once-only approval, threads, and record back-citations", async ({ browser, page }) => {
    await signIn(page, "admin-1 · acceptance");

    await open(page, "Messages", "Channels");
    await expect(page.getByRole("heading", { name: "Channels", exact: true })).toBeVisible();

    const roomName = `ops-room-${crypto.randomUUID().slice(0, 6)}`;
    await page.getByRole("button", { name: "New channel" }).first().click();
    const createDialog = page.getByRole("dialog");
    await createDialog.getByRole("textbox", { name: "Channel name" }).fill(roomName);
    await createDialog.getByRole("button", { name: "Create" }).click();

    await expect(page.getByRole("heading", { name: roomName, exact: true })).toBeVisible();
    const channelId = new URL(page.url()).searchParams.get("channel")!;
    expect(channelId).toBeTruthy();

    const composer = page.getByRole("textbox", { name: "Message" });
    await composer.fill("Kickoff check before vendor release.");
    await composer.press("Enter");
    await expect(page.getByText("Kickoff check before vendor release.")).toBeVisible();

    await page.getByRole("button", { name: "Create poll" }).click();
    const pollDialog = page.getByRole("dialog");
    await pollDialog.getByRole("textbox", { name: "Question" }).fill("Release window?");
    await pollDialog.getByRole("textbox", { name: "Poll option 1" }).fill("Morning");
    await pollDialog.getByRole("textbox", { name: "Poll option 2" }).fill("Afternoon");
    await pollDialog.getByRole("button", { name: "Create poll" }).click();
    await expect(page.getByText("Release window?")).toBeVisible();
    await page.getByRole("button", { name: /^Morning/ }).click();
    await expect(page.getByText("1 votes")).toBeVisible();

    const privateTaskId = `TASK-PRIV-${crypto.randomUUID().slice(0, 6)}`;
    await submit(page, "work.task.create", "work.task", privateTaskId, {
      title: "Executive margin review",
      ref: `work.channel/${channelId}`,
      candidates: ["admin-1"],
    }, 0);

    const cardMsgId = `MSG-${crypto.randomUUID()}`;
    await submit(page, "work.message.post", "work.message", cardMsgId, {
      channel: channelId,
      body: "Inspecting executive task card inline",
      refs: [`work.task/${privateTaskId}`],
      clientBatchId: crypto.randomUUID(),
    }, 0);

    await expect(page.getByText("Inspecting executive task card inline")).toBeVisible();
    await expect(page.getByText("Executive margin review")).toBeVisible();

    const peerContext = await browser.newContext();
    const peerPage = await peerContext.newPage();
    try {
      await signIn(peerPage, "user-1 · acceptance");
      await submit(peerPage, "work.channel.join", "work.channel", channelId, {});
      await peerPage.goto(`/messages/channels?channel=${encodeURIComponent(channelId)}`);
      await expect(peerPage.getByText("Inspecting executive task card inline")).toBeVisible();
      await expect(peerPage.getByText("Executive margin review")).toHaveCount(0);
      await expect(peerPage.getByText("You cannot see this record")).toBeVisible();
    } finally {
      await peerContext.close();
    }

    await page.getByRole("button", { name: "Done" }).first().click();
    const confirmComplete = page.getByRole("dialog");
    if (await confirmComplete.count()) {
      const runBtn = confirmComplete.getByRole("button", { name: "Done" });
      if (await runBtn.count()) await runBtn.click();
    }

    const suffix = Date.now().toString(36);
    const askObj = `chask${suffix}`;
    const askType = `sales.${askObj}`;
    await submit(page, "build.object.create", "build.object", `ASK-CH-${suffix}`, {
      project: "sales",
      name: askObj,
      title: "Channel dispatch",
      plural: "Channel dispatches",
      display: "title",
      fields: [
        { name: "title", title: "Title", type: "text", required: true, search: true },
        { name: "dispatched", title: "Dispatched note", type: "text" },
      ],
      states: [{ name: "open", title: "Open", tone: "info" }],
      access: [{ role: "user", read: "all", create: true, edit: true, archive: true }],
      actionTypes: [{ ref: { app: "build", kind: "action", name: `${askType}.send` } }],
    });
    await submit(page, "build.actiontype.create", "build.actiontype", `ASK-CH-ACT-${suffix}`, {
      project: "sales",
      name: `${askType}.send`,
      object: askType,
      definition: {
        name: "send",
        title: "Dispatch supplier confirmation",
        from: ["open"],
        ask: "Sends supplier confirmation from channel context.",
        inputs: [{ name: "note", title: "Note", type: "text", required: true }],
        transaction: {
          subject: askType,
          steps: [{
            name: "write",
            kind: "update",
            target: { type: askType, id: "$subject" },
            changes: [{ field: "dispatched", expr: { kind: "text", ref: "input.note" } }],
          }],
        },
      },
    });
    await submit(page, "build.actiontype.publish", "build.actiontype", `ASK-CH-ACT-${suffix}`, {});
    await submit(page, "build.object.publish", "build.object", `ASK-CH-${suffix}`, {});
    await submit(page, `${askType}.create`, askType, "DSP-1", { title: "Supplier Batch #9" });

    const session = await page.evaluate(() => JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string });
    const me = await (await page.request.get("/v1/me", {
      headers: { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant },
    })).json() as { principalId: string };
    const allActions = await (await page.request.get("/v1/actions", {
      headers: { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant },
    })).json() as Api.Action[];
    const sendAction = allActions.find((entry) => entry.schema === `${askType}.send`);
    const answerAction = allActions.find((entry) => entry.schema === "work.question.answer");
    const idemKey = `ch-ask-${suffix}`;
    const aiHeaders: Record<string, string> = {
      authorization: `Bearer ${session.token}`,
      "platform-tenant": session.tenant,
      "Platform-AI-Caller": JSON.stringify({ kind: "mcp", name: "claude-code", tool: `${askType}.send`, channel: channelId }),
    };
    if (sendAction?.schemaVersion?.version) aiHeaders["Platform-Schema-Version"] = sendAction.schemaVersion.version;
    const aiRes = await page.request.post("/v1/submissions", {
      headers: aiHeaders,
      data: {
        tenantId: session.tenant,
        principalId: me.principalId,
        authority: "build",
        idempotencyKey: idemKey,
        target: { type: askType, id: "DSP-1" },
        schema: { name: `${askType}.send`, version: 1 },
        payload: Buffer.from(JSON.stringify({ note: "Approved in channel" })).toString("base64"),
      },
    });
    expect(aiRes.ok()).toBeTruthy();

    const streamBeforeApprove = await (await page.request.get(`/v1/messages/stream?channel=${encodeURIComponent(channelId)}`, {
      headers: { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant },
    })).json() as Api.MessageStreamView;
    const inlineQuestionId = streamBeforeApprove.messages?.find((m) => m.kind === "question" && m.questionId)?.questionId ?? "";
    expect(inlineQuestionId).toBeTruthy();

    await page.goto(`/messages/channels?channel=${encodeURIComponent(channelId)}`);
    await expect(page.getByText("Dispatch supplier confirmation").first()).toBeVisible();
    await expect(page.getByText("Approved in channel").first()).toBeVisible();
    await page.getByRole("button", { name: "Approve", exact: true }).click();
    await expect(page.getByText("Question approved.", { exact: true }).first()).toBeVisible();
    await expect(page.getByRole("button", { name: "Approve", exact: true })).toHaveCount(0);

    const secondHeaders: Record<string, string> = {
      authorization: `Bearer ${session.token}`,
      "platform-tenant": session.tenant,
    };
    if (answerAction?.schemaVersion?.version) secondHeaders["Platform-Schema-Version"] = answerAction.schemaVersion.version;
    const duplicateAnswer = await page.request.post("/v1/submissions", {
      headers: secondHeaders,
      data: {
        tenantId: session.tenant,
        principalId: me.principalId,
        authority: "work",
        idempotencyKey: `dup-answer-${suffix}`,
        target: { type: "work.question", id: inlineQuestionId },
        schema: { name: "work.question.answer", version: 1 },
        payload: Buffer.from(JSON.stringify({ choice: "approve" })).toString("base64"),
      },
    });
    expect(duplicateAnswer.status()).toBe(409);

    const afterDispatch = await (await page.request.get(`/v1/records/${encodeURIComponent(askType)}/DSP-1`, {
      headers: { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant },
    })).json() as Api.RecordView;
    expect(afterDispatch.values?.dispatched).toBe("Approved in channel");

    await page.getByText("Kickoff check before vendor release.").hover();
    await page.getByRole("button", { name: "Reply in thread" }).first().click();

    const threadPanel = page.getByRole("complementary", { name: "Thread" });
    await expect(threadPanel).toBeVisible();
    const threadComposer = threadPanel.getByRole("textbox", { name: "Message" });
    await threadComposer.fill("Thread follow-up logged without main-stream noise.");
    await threadComposer.press("Enter");
    await expect(threadPanel.getByText("Thread follow-up logged without main-stream noise.")).toBeVisible();

    await page.goto(`/ontology/objects/work.task/${encodeURIComponent(privateTaskId)}/activity`);
    await expect(page.getByText("Mentioned in conversation")).toBeVisible();
    await expect(page.getByRole("link", { name: `#${roomName}` })).toBeVisible();
  });
});
