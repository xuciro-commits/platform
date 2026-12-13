import { expect, test } from "@playwright/test";
import type { Api } from "../src/host";
import { open, signIn, submit } from "./support";

const SAMPLE_PNG_BASE64 =
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";

test.describe("messages · stage 10 & P10.1 enterprise communication gate", () => {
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

  test("instant # record picker with type chips, @ real-name mention capsule, searchable emoji reaction popover zero-drift, quote-reply, thread title, one-click to-do, and saved bookmarks", async ({ page }) => {
    await signIn(page, "admin-1 · acceptance");
    await open(page, "Messages", "Channels");

    const session = await page.evaluate(() => JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string });
    const members = await (await page.request.get("/v1/member-directory", {
      headers: { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant },
    })).json() as Api.MemberOption[];
    const user1Name = members.find((m) => m.id === "user-1")?.name ?? "user-1";

    const roomName = `raven-ux-${crypto.randomUUID().slice(0, 6)}`;
    await page.getByRole("button", { name: "New channel" }).first().click();
    const createDialog = page.getByRole("dialog");
    await createDialog.getByRole("textbox", { name: "Channel name" }).fill(roomName);
    await createDialog.getByRole("button", { name: "Create" }).click();
    await expect(page.getByRole("heading", { name: roomName, exact: true })).toBeVisible();

    await page.getByRole("button", { name: "Attach a record", exact: true }).click();
    await expect(page.getByRole("button", { name: "All types", exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Opportunity", exact: true }).click();
    await expect(page.getByText("冲压线改造").first()).toBeVisible();
    await page.getByText("冲压线改造").first().click();
    await expect(page.getByText("Opportunity · 冲压线改造")).toBeVisible();

    await page.getByRole("button", { name: "Mention a member", exact: true }).click();
    await expect(page.getByText("@assistant")).toBeVisible();
    await page.getByText("@user-1").first().click();
    await expect(page.getByText(`@${user1Name}`).first()).toBeVisible();

    const composer = page.getByRole("textbox", { name: "Message" });
    await composer.pressSequentially("Confirm retrofit schedule by Friday");
    await composer.press("Enter");

    await expect(page.getByText("Confirm retrofit schedule by Friday")).toBeVisible();
    await expect(page.getByText(`@${user1Name}`).first()).toBeVisible();
    await expect(page.getByText("@user-1")).toHaveCount(0);
    await expect(page.getByRole("button", { name: "冲压线改造", exact: true })).toBeVisible();

    const firstRow = page.getByText("Confirm retrofit schedule by Friday").first();
    await firstRow.hover();
    await page.getByRole("button", { name: "Add reaction" }).first().click();
    const reactionPopover = page.getByRole("dialog", { name: "Add reaction" });
    await expect(reactionPopover).toBeVisible();
    await page.waitForTimeout(220);
    const reactionBoxBefore = (await reactionPopover.boundingBox())!;
    expect(reactionBoxBefore.x).toBeGreaterThan(350);
    await page.mouse.move(reactionBoxBefore.x + reactionBoxBefore.width / 2, reactionBoxBefore.y + reactionBoxBefore.height / 2);
    await page.waitForTimeout(260);
    const reactionBoxAfter = (await reactionPopover.boundingBox())!;
    expect(Math.abs(reactionBoxAfter.x - reactionBoxBefore.x)).toBeLessThanOrEqual(0.5);
    expect(Math.abs(reactionBoxAfter.y - reactionBoxBefore.y)).toBeLessThanOrEqual(0.5);
    await reactionPopover.getByRole("button", { name: "🎉 Celebrate" }).first().click();
    await expect(page.getByRole("button", { name: "🎉 1", exact: true })).toBeVisible();

    await firstRow.hover();
    await page.getByRole("button", { name: "More options" }).first().click();
    const moreMenu = page.getByRole("menu", { name: "More options" });
    await expect(moreMenu).toBeVisible();
    await page.waitForTimeout(220);
    const moreBoxBefore = (await moreMenu.boundingBox())!;
    expect(moreBoxBefore.x).toBeGreaterThan(400);
    await page.mouse.move(moreBoxBefore.x + moreBoxBefore.width / 2, moreBoxBefore.y + moreBoxBefore.height / 2);
    await page.waitForTimeout(260);
    const moreBoxAfter = (await moreMenu.boundingBox())!;
    expect(Math.abs(moreBoxAfter.x - moreBoxBefore.x)).toBeLessThanOrEqual(0.5);
    expect(Math.abs(moreBoxAfter.y - moreBoxBefore.y)).toBeLessThanOrEqual(0.5);
    await page.keyboard.press("Escape");
    await expect(moreMenu).toBeHidden();

    await firstRow.hover();
    await page.getByRole("button", { name: "Reply", exact: true }).first().click();
    await expect(page.getByText("Replying to")).toBeVisible();
    await composer.fill("Field team confirmed slot.");
    await composer.press("Enter");
    await expect(page.getByText("Field team confirmed slot.")).toBeVisible();

    await firstRow.hover();
    await page.getByRole("button", { name: "Create to-do", exact: true }).first().click();
    const todoDialog = page.getByRole("dialog", { name: "Create to-do" });
    await expect(todoDialog).toBeVisible();
    await expect(todoDialog.getByRole("textbox", { name: "To-do title" })).toHaveValue("Confirm retrofit schedule by Friday");
    await todoDialog.getByRole("button", { name: "Create to-do", exact: true }).click();
    await expect(todoDialog).toBeHidden();
    await expect(page.getByText("Created to-do from message")).toBeVisible();

    await firstRow.hover();
    await page.getByRole("button", { name: "Reply in thread", exact: true }).first().click();
    const threadPanel = page.getByRole("complementary", { name: "Thread" });
    await expect(threadPanel).toBeVisible();
    await threadPanel.getByRole("button", { name: "Set thread title", exact: true }).click();
    const topicInput = threadPanel.getByRole("textbox", { name: "Thread title" });
    await topicInput.fill("Stamping retrofit sign-off");
    await topicInput.press("Enter");
    await expect(threadPanel.getByText("Stamping retrofit sign-off").first()).toBeVisible();

    const threadComposer = threadPanel.getByRole("textbox", { name: "Message" });
    await threadComposer.fill("Payment milestone clause verified.");
    await threadComposer.press("Enter");
    await expect(threadPanel.getByText("Payment milestone clause verified.")).toBeVisible();
    await expect(page.getByRole("button", { name: "Stamping retrofit sign-off · 1 reply", exact: true })).toBeVisible();

    await firstRow.hover();
    await page.getByRole("button", { name: "Save to bookmarks", exact: true }).first().click();

    await open(page, "Messages", "Threads");
    await expect(page.getByText("Stamping retrofit sign-off")).toBeVisible();

    await open(page, "Messages", "Saved messages");
    await expect(page.getByText(/Confirm retrofit schedule by Friday/)).toBeVisible();
    await expect(page.getByRole("button", { name: "冲压线改造", exact: true })).toBeVisible();
  });

  test("P10.1 enterprise IM: clipboard screenshot paste + inline thumbnail & lightbox, emoji search, scheduled queue & restore, mark unread, forward, channel edit & kick, and 3-person group DM", async ({ page }) => {
    await signIn(page, "admin-1 · acceptance");
    await open(page, "Messages", "Channels");

    const sourceRoom = `p10-src-${crypto.randomUUID().slice(0, 6)}`;
    const destRoom = `p10-dst-${crypto.randomUUID().slice(0, 6)}`;

    await page.getByRole("button", { name: "New channel" }).first().click();
    let createDialog = page.getByRole("dialog");
    await createDialog.getByRole("textbox", { name: "Channel name" }).fill(destRoom);
    await createDialog.getByRole("button", { name: "Create" }).click();
    await expect(page.getByRole("heading", { name: destRoom, exact: true })).toBeVisible();
    const destChannelId = new URL(page.url()).searchParams.get("channel")!;

    await page.getByRole("button", { name: "New channel" }).first().click();
    createDialog = page.getByRole("dialog");
    await createDialog.getByRole("textbox", { name: "Channel name" }).fill(sourceRoom);
    await createDialog.getByRole("button", { name: /^Initial members/ }).click();
    await page.getByRole("option", { name: /田雪|user-1/ }).first().click();
    await page.keyboard.press("Escape");
    await createDialog.getByRole("button", { name: "Create" }).click();
    await expect(page.getByRole("heading", { name: sourceRoom, exact: true })).toBeVisible();

    const composer = page.getByRole("textbox", { name: "Message" });
    await composer.focus();
    await composer.evaluate((el, b64) => {
      const bin = atob(b64);
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i += 1) bytes[i] = bin.charCodeAt(i);
      const file = new File([bytes], "image.png", { type: "image/png" });
      const dt = new DataTransfer();
      dt.items.add(file);
      const evt = new ClipboardEvent("paste", { bubbles: true, cancelable: true, clipboardData: dt });
      el.dispatchEvent(evt);
    }, SAMPLE_PNG_BASE64);

    await expect(page.locator("img[alt^='screenshot-']").first()).toBeVisible();

    await page.getByRole("button", { name: "Insert emoji", exact: true }).click();
    const emojiDialog = page.getByRole("dialog", { name: "Insert emoji" });
    await expect(emojiDialog).toBeVisible();
    await emojiDialog.getByRole("textbox", { name: "Search emoji" }).fill("factory");
    await emojiDialog.getByRole("button", { name: "🏭 Factory" }).click();

    await composer.pressSequentially(" Visual inspection ready");
    await composer.press("Enter");

    await expect(page.getByText(/🏭 Visual inspection ready/)).toBeVisible();
    const streamImg = page.locator("img[alt^='screenshot-']").first();
    await expect(streamImg).toBeVisible();
    await expect.poll(async () => streamImg.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);

    await streamImg.click();
    const lightbox = page.getByRole("dialog");
    await expect(lightbox).toBeVisible();
    await page.keyboard.press("Escape");

    await composer.fill("Scheduled vendor cutoff reminder");
    await page.getByRole("button", { name: "Schedule message", exact: true }).click();
    const schedDialog = page.getByRole("dialog", { name: "Schedule message" });
    await expect(schedDialog).toBeVisible();
    await schedDialog.getByRole("button", { name: "Schedule message", exact: true }).click();
    await expect(schedDialog).toBeHidden();
    await expect(composer).toHaveText("");

    await expect(page.getByText("1 scheduled")).toBeVisible();
    await page.getByRole("button", { name: "Manage scheduled", exact: true }).click();
    const manageDialog = page.getByRole("dialog", { name: "Scheduled messages" });
    await expect(manageDialog.getByText("Scheduled vendor cutoff reminder")).toBeVisible();
    await manageDialog.getByRole("button", { name: "Restore to draft", exact: true }).click();
    await expect(manageDialog).toBeHidden();
    await expect(page.getByText("1 scheduled")).toHaveCount(0);
    await expect(composer).toHaveText("Scheduled vendor cutoff reminder");
    await composer.fill("");

    const targetRow = page.getByText(/🏭 Visual inspection ready/).first();
    await targetRow.hover();
    await page.getByRole("button", { name: "More options" }).first().click();
    await page.getByRole("menuitem", { name: "Mark as unread", exact: true }).click();
    await expect(page.getByText("New messages", { exact: true })).toBeVisible();
    await page.waitForTimeout(1050);
    await expect(page.getByText("New messages", { exact: true })).toBeVisible();

    await targetRow.hover();
    await page.getByRole("button", { name: "More options" }).first().click();
    await page.getByRole("menuitem", { name: "Forward message", exact: true }).click();
    const fwdDialog = page.getByRole("dialog", { name: "Forward message" });
    await fwdDialog.getByRole("combobox", { name: /^Destination/ }).or(fwdDialog.getByRole("button", { name: /^Destination/ })).click();
    await page.getByRole("option", { name: new RegExp(`#${destRoom}`) }).click();
    await fwdDialog.getByRole("textbox", { name: "Add a note" }).fill("FYI cross-channel handoff");
    await fwdDialog.getByRole("button", { name: "Forward", exact: true }).click();
    await expect(fwdDialog).toBeHidden();

    await page.getByRole("button", { name: "Channel details", exact: true }).click();
    const detailsPane = page.getByRole("complementary", { name: "Channel details" });
    await expect(detailsPane).toBeVisible();
    await detailsPane.getByRole("button", { name: "Edit channel", exact: true }).click();
    const editDialog = page.getByRole("dialog", { name: "Edit channel" });
    await editDialog.getByRole("textbox", { name: "Channel description" }).fill("Updated quality gate charter");
    await editDialog.getByRole("button", { name: "Save changes", exact: true }).click();
    await expect(editDialog).toBeHidden();
    await expect(page.getByText("Updated quality gate charter").first()).toBeVisible();

    await expect(detailsPane.getByText("Members (2)")).toBeVisible();
    await detailsPane.getByRole("button", { name: "Remove member" }).first().click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Remove member", exact: true }).click();
    await expect(detailsPane.getByText("Members (1)")).toBeVisible();

    await page.goto(`/messages/channels?channel=${encodeURIComponent(destChannelId)}`);
    await expect(page.getByText(/FYI cross-channel handoff/)).toBeVisible();
    await expect(page.getByText(/Visual inspection ready/)).toBeVisible();

    await page.goto("/messages/channels?create=direct");
    const dmDialog = page.getByRole("dialog", { name: "New direct message" });
    await expect(dmDialog).toBeVisible();
    await dmDialog.getByRole("button", { name: /^Members/ }).click();
    const dmOptions = page.getByRole("listbox").getByRole("option");
    await dmOptions.nth(0).click();
    await dmOptions.nth(1).click();
    await page.keyboard.press("Escape");
    await dmDialog.getByRole("textbox", { name: "Group conversation name" }).fill("Launch War Room");
    await dmDialog.getByRole("button", { name: "Start conversation", exact: true }).click();
    await expect(dmDialog).toBeHidden();

    await expect(page.getByRole("heading", { name: "Launch War Room", exact: true })).toBeVisible();
    await expect(page.getByText("3 members", { exact: true })).toBeVisible();
    const gdmChannelId = new URL(page.url()).searchParams.get("channel")!;
    expect(gdmChannelId).toMatch(/^GDM-/);

    const botName = `release-bot-${crypto.randomUUID().slice(0, 5)}`;
    const dlgId = `DLG-IM-${crypto.randomUUID().slice(0, 6)}`;
    await submit(page, "agent.delegation.create", "agent.delegation", dlgId, {
      name: botName,
      title: "Release Sentinel",
      channel: gdmChannelId,
      agent: "claude",
      prompt: "Watch release war room questions and assist operators.",
      onBehalf: "admin-1",
      notify: "needed",
    }, 0);
    await submit(page, "agent.delegation.publish", "agent.delegation", dlgId, {});

    await page.reload();
    await expect(page.getByRole("heading", { name: "Launch War Room", exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Mention a member", exact: true }).click();
    await expect(page.getByText("Release Sentinel")).toBeVisible();
    await expect(page.getByText(`@agent:${botName}`)).toBeVisible();
    await page.getByText("@assistant").first().click();

    const gdmComposer = page.getByRole("textbox", { name: "Message" });
    await gdmComposer.pressSequentially("Summarize war room readiness");
    await gdmComposer.press("Enter");

    await expect(page.getByText(/Summarize war room readiness/)).toBeVisible();
    const session = await page.evaluate(() => JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string });
    await expect.poll(async () => {
      const streamRes = await page.request.get(`/v1/messages/stream?channel=${encodeURIComponent(gdmChannelId)}`, {
        headers: { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant },
      });
      const streamData = (await streamRes.json()) as Api.MessageStreamView;
      return streamData.messages.some((m) => m.by === "assistant" && Boolean(m.body?.trim()));
    }, { timeout: 15_000 }).toBe(true);
  });

  test("Stage 11 omnichannel conversation runtime: external IM bridge, public webchat handoff, specialist takeover, L3 timeline archive, and operations dashboard", async ({ browser, page }) => {
    await signIn(page, "admin-1 · acceptance");
    await open(page, "Messages", "Service operations");
    await expect(page.getByRole("heading", { name: "Service operations", exact: true })).toBeVisible();
    await expect(page.getByText("Omnichannel sessions")).toBeVisible();

    await page.getByRole("button", { name: "External IM bridges", exact: true }).click();
    const bridgeDialog = page.getByRole("dialog", { name: "External IM bridges" });
    await expect(bridgeDialog).toBeVisible();
    await bridgeDialog.getByRole("textbox", { name: "Your name" }).fill("白依宁");
    await bridgeDialog.getByRole("textbox", { name: "Company or organization" }).fill("北风工具");
    await bridgeDialog.getByRole("textbox", { name: "External room ID" }).fill(`wecom-bf-${crypto.randomUUID().slice(0, 5)}`);
    await bridgeDialog.getByRole("textbox", { name: "How can we help?" }).fill("Please confirm delivery window for 冲压线改造.");
    await bridgeDialog.getByRole("button", { name: "Send test message", exact: true }).click();
    await expect(bridgeDialog.getByText("Inbound message routed to Conversation Runtime")).toBeVisible();
    await bridgeDialog.getByRole("button", { name: "Done", exact: true }).click();
    await expect(bridgeDialog).toBeHidden();

    const visitorContext = await browser.newContext();
    const visitorPage = await visitorContext.newPage();
    try {
      await visitorPage.goto("/webchat?tenant=acceptance");
      await expect(visitorPage.getByText("Start a live support conversation")).toBeVisible();
      await visitorPage.getByRole("textbox", { name: "Your name" }).fill("白依宁");
      await visitorPage.getByRole("textbox", { name: "Company or organization" }).fill("北风工具");
      await visitorPage.getByRole("textbox", { name: "How can we help?" }).fill("Need revised terms for 冲压线改造");
      await visitorPage.getByRole("button", { name: "Start live chat", exact: true }).click();
      await expect(visitorPage.getByText("Need revised terms for 冲压线改造")).toBeVisible();

      await visitorPage.getByRole("button", { name: "Talk to human", exact: true }).click();
      await expect(visitorPage.getByText("Connecting human specialist…").first()).toBeVisible();

      await page.getByRole("button", { name: "Refresh", exact: true }).click();
      await expect(page.getByText("1 Waiting for specialist").first()).toBeVisible();
      await expect(page.getByText("Live attention queue")).toBeVisible();
      await expect(page.getByRole("link", { name: "Customer · 北风工具" }).first()).toBeVisible();
      await expect(page.getByText("sales.customer/CUS-001")).toHaveCount(0);

      await page.getByRole("button", { name: "Open conversation" }).first().click();
      await expect(page.getByText("Need revised terms for 冲压线改造").first()).toBeVisible();

      const agentComposer = page.getByRole("textbox", { name: "Message" });
      await agentComposer.fill("Revised terms for 冲压线改造 have been dispatched today.");
      await agentComposer.press("Enter");
      await expect(page.getByText("Revised terms for 冲压线改造 have been dispatched today.").first()).toBeVisible();

      await expect(visitorPage.getByText("Revised terms for 冲压线改造 have been dispatched today.").first()).toBeVisible();
      await expect(visitorPage.getByText("Specialist", { exact: true }).first()).toBeVisible();

      const copilotPane = page.getByRole("complementary", { name: "Live copilot" });
      await expect(copilotPane).toBeVisible();
      await expect(copilotPane.getByRole("button", { name: "Send official PDF" }).first()).toBeVisible();
      await copilotPane.getByRole("button", { name: "Send official PDF" }).first().click();
      await expect(page.getByText("Official PDF sent to conversation").first()).toBeVisible();

      const visitorPdfBtn = visitorPage.getByRole("button", { name: /\.pdf \(/ }).first();
      await expect(visitorPdfBtn).toBeVisible();
      await visitorPdfBtn.click();
      const visitorPdfCanvas = visitorPage.getByRole("dialog").locator("canvas[aria-label='Page 1']");
      await expect(visitorPdfCanvas).toBeVisible();
      await expect.poll(async () => visitorPdfCanvas.evaluate((el: HTMLCanvasElement) => el.width)).toBeGreaterThan(0);
      await visitorPage.keyboard.press("Escape");

      await copilotPane.getByRole("button", { name: "Close & archive", exact: true }).click();
      await expect(copilotPane.getByText("Session archived to CRM timeline")).toBeVisible();
      await expect(visitorPage.getByText("AI service summary")).toBeVisible();
    } finally {
      await visitorContext.close();
    }

    await open(page, "Messages", "Service operations");
    await expect(page.getByRole("heading", { name: "Recent closed summaries", exact: true })).toBeVisible();
    const filterBox = page.getByPlaceholder("Filter summaries, customers, or record IDs…");
    await filterBox.fill("北风工具");
    await expect(page.getByText("Human assisted").first()).toBeVisible();
    await expect(page.getByRole("link", { name: "Customer · 北风工具" }).first()).toBeVisible();

    await page.goto("/ontology/objects/sales.customer/CUS-001");
    await page.getByRole("button", { name: "More actions" }).click();
    await page.getByRole("menuitem", { name: "Generate official PDF", exact: true }).click();
    await expect(page.getByText("Official PDF archived to record files").first()).toBeVisible();
    const recordPdfCanvas = page.getByRole("dialog").locator("canvas[aria-label='Page 1']");
    await expect(recordPdfCanvas).toBeVisible();
    await expect.poll(async () => recordPdfCanvas.evaluate((el: HTMLCanvasElement) => el.width)).toBeGreaterThan(0);
    await page.keyboard.press("Escape");

    await page.getByRole("navigation", { name: "Tabs" }).getByRole("link", { name: "Files", exact: true }).click();
    await expect(page.getByText(/北风工具-CUS-001\.pdf/).first()).toBeVisible();

    await page.goto("/ontology/objects/sales.customer/CUS-001/activity");
    await expect(page.getByText("AI conversation summary").first()).toBeVisible();
    await expect(page.getByText(/Revised terms for 冲压线改造 have been dispatched today\./).first()).toBeVisible();
  });
});
