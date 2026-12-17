import { createServer } from "node:http";
import { expect, test } from "@playwright/test";
import { expectRevision, signIn, submit } from "./support";

test("Xirang product page: Smart Views show localized product captures without signing in", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 960 });
  await page.goto("/site/xirang");
  await page.getByRole("link", { name: "See Smart Views", exact: true }).click();
  await expect(page).toHaveURL(/\/site\/xirang#smart-views$/);
  const gallery = page.locator("#smart-views");
  await expect(gallery.getByRole("heading", { level: 2 })).toHaveText("Make the workspace yours.");
  const panel = gallery.getByRole("tabpanel");
  const tabs = gallery.getByRole("tablist", { name: "Smart view examples" });
  const draft = tabs.getByRole("tab", { name: "Generate & save" });
  await expect(draft).toHaveAttribute("aria-selected", "true");
  await expect(panel.getByText("Product capture · Test model response")).toBeVisible();
  const picture = panel.getByRole("img");
  await expect(picture).toHaveCSS("background-image", /compose\.en\.light\.webp/);
  await draft.focus();
  await draft.press("ArrowRight");
  const desk = tabs.getByRole("tab", { name: "Ticket desk" });
  await expect(desk).toBeFocused();
  await desk.press("Enter");
  await expect(picture).toHaveCSS("background-image", /desk\.en\.light\.webp/);

  await page.getByRole("button", { name: "Switch language", exact: true }).click();
  await expect(gallery.getByRole("heading", { level: 2 })).toHaveText(/把你办事的方式，\s*做成界面。/);
  await page.getByRole("button", { name: /Switch appearance|切换外观/ }).click();
  await page.setViewportSize({ width: 390, height: 844 });
  await gallery.getByRole("tab", { name: "工序工时" }).click();
  await expect(picture).toHaveCSS("background-image", /routing\.zh\.dark\.webp/);
  await expect(panel.getByText(/18\.5/)).toBeVisible();
  expect(await gallery.evaluate(node => node.scrollWidth)).toBeLessThanOrEqual(390);
  const enlarge = panel.getByRole("button", { name: "查看大图" });
  await enlarge.click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("img")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(enlarge).toBeFocused();
});

test("Smart View film plays in view, respects a manual pause and preserves the original still", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 960 });
  await page.goto("/site/xirang#smart-views-relationships");
  const gallery = page.locator("#smart-views");
  const tab = gallery.getByRole("tab", { name: "Customer relationships", exact: true });
  const panel = gallery.getByRole("tabpanel");
  const film = panel.locator("[data-smart-view-film]");
  const video = film.locator("video");
  await expect(tab).toHaveAttribute("aria-selected", "true");
  await film.scrollIntoViewIfNeeded();
  const ctl = (label: string) => panel.getByRole("button", { name: label, exact: true });
  await expect.poll(() => video.evaluate((node: HTMLVideoElement) => node.currentTime)).toBeGreaterThan(0.15);
  await expect(video.locator("source").first()).toHaveAttribute("type", 'video/mp4; codecs="av01.0.12M.10"');
  await expect(video.locator("source").nth(1)).toHaveAttribute("src", /-h264\.mp4$/);
  expect(await video.evaluate((node: HTMLVideoElement) => [node.loop, node.muted, node.playsInline, node.duration]))
    .toEqual([true, true, true, 12]);
  await ctl("Pause film").press("Enter");
  await expect(ctl("Play film")).toBeFocused();
  await expect.poll(() => video.evaluate((node: HTMLVideoElement) => node.paused)).toBe(true);
  await page.getByRole("heading", { level: 1 }).evaluate(node => node.scrollIntoView({ block: "start" }));
  await expect(film).not.toBeInViewport({ ratio: 0.35 });
  await film.scrollIntoViewIfNeeded();
  await expect(ctl("Play film")).toBeVisible();
  expect(await video.evaluate((node: HTMLVideoElement) => node.paused)).toBe(true);
  await ctl("Play film").click();
  await expect(ctl("Pause film")).toBeVisible();
  await page.getByRole("heading", { level: 1 }).evaluate(node => node.scrollIntoView({ block: "start" }));
  await expect(film).not.toBeInViewport({ ratio: 0.35 });
  await expect.poll(() => video.evaluate((node: HTMLVideoElement) => node.paused)).toBe(true);
  await film.scrollIntoViewIfNeeded();
  await expect(ctl("Pause film")).toBeVisible();
  await ctl("Enlarge product capture").click();
  await expect(page.getByRole("dialog").getByRole("img")).toBeVisible();
  await page.keyboard.press("Escape");
  await gallery.getByRole("tab", { name: "Generate & save", exact: true }).click();
  await expect(gallery.locator("video")).toHaveCount(0);
});

test("Smart View film has an H.264 fallback and never loads motion with reduced motion", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const requestPath = /\/relationship-film\/.*\.mp4$/;
  const requests: string[] = [];
  page.on("request", request => { if (requestPath.test(request.url())) requests.push(request.url()); });
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/site/xirang#smart-views-relationships");
  const gallery = page.locator("#smart-views");
  const film = gallery.locator("[data-smart-view-film]");
  await film.scrollIntoViewIfNeeded();
  await expect.poll(() => film.locator("img").evaluate((image: HTMLImageElement) => image.naturalWidth)).toBe(1440);
  await expect(film.locator("video")).toHaveCount(0);
  await expect(gallery.getByRole("button", { name: "Play film", exact: true })).toHaveCount(0);
  expect(requests).toEqual([]);
  expect(await gallery.evaluate(node => node.scrollWidth)).toBeLessThanOrEqual(390);
  await page.route("**/xirang-smart-map-2880p-av1.mp4", route => route.abort());
  await page.emulateMedia({ reducedMotion: "no-preference" });
  const fallback = film.locator("video");
  await expect.poll(() => fallback.evaluate((node: HTMLVideoElement) => node.videoWidth)).toBe(1920);
  await expect.poll(() => fallback.evaluate((node: HTMLVideoElement) => node.currentTime)).toBeGreaterThan(0.15);
});

test.describe.serial("declarative public portal and same-origin knowledge base", () => {
  test("portal: public landing, live four-mode runtime sandbox, bilingual switch, and linked Markdown docs", async ({ page }) => {
    await page.goto("/welcome");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

    await page.getByRole("radio", { name: /Board|看板/ }).click();
    const transitionBtn = page.getByRole("button", { name: /^→ / }).first();
    await expect(transitionBtn).toBeVisible();
    await transitionBtn.click();
    await expect(page.getByText(/Revision 2|修订 2/)).toBeVisible();

    await page.getByRole("radio", { name: /YAML & MCP|YAML 与 MCP 工具/ }).click();
    await expect(page.getByText("revenue_opportunity_markwon")).toBeVisible();

    await page.getByRole("button", { name: /Switch language|切换语言/ }).click();
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

    await page.goto("/site/xirang");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await expect(page.getByRole("navigation", { name: /Chapter navigation|章节同级导览/ })).toBeVisible();
    await page.getByRole("tab", { name: /Single-Lane Commit|单车道事务裁决/ }).click();

    await page.goto("/site/solutions");
    await expect(page.getByText(/25 (packages|个产品包)/)).toBeVisible();
    await page.getByRole("textbox", { name: /Search packages|搜索产品包/ }).fill("corporate");
    await page.getByRole("link", { name: /Corporate entities|企业主体与合规/ }).first().click();
    await expect(page).toHaveURL(/\/site\/package-corporate$/);
    await expect(page.getByRole("heading", { level: 1 })).toContainText(/Corporate entities|企业主体与合规/);
    await page.goto("/site/architecture");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

    await page.goto("/site/ledger");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

    await page.goto("/site/pricing");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await page.getByRole("radio", { name: /Air-Gapped|离线机房/ }).click();

    await page.goto("/site/roadmap");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await page.getByRole("radio", { name: /In progress|进行中/ }).click();

    await page.goto("/site/legal");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await page.getByRole("tab", { name: /Data Sovereignty|数据主权|数据权利/ }).click();

    await page.goto("/site/company");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await expect(page.getByRole("navigation", { name: /Chapter navigation|章节同级导览/ })).toBeVisible();

    await page.goto("/site/services");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

    await page.goto("/site/industries");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

    await page.goto("/site/contact");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

    await page.goto("/docs/architecture/single-lane-kernel");
    await expect(page.getByRole("heading", { level: 1 })).toContainText(/Data & Transactions|数据与事务/);

    await page.getByRole("radio", { name: /^Markdown$/ }).click();
    await expect(page.getByText("single-lane-kernel.md")).toBeVisible();
    await page.getByRole("radio", { name: /Reading view|阅读视图/ }).click();

    const mdRes = await page.request.get("/docs/architecture/single-lane-kernel.md");
    expect(mdRes.status()).toBe(200);
    expect(await mdRes.text()).toContain("POST /v1/submissions");

    const llmsRes = await page.request.get("/llms.txt");
    expect(llmsRes.status()).toBe(200);
    const llmsText = await llmsRes.text();
    expect(llmsText).toContain("/docs/architecture/single-lane-kernel.md");
    expect(llmsText).not.toContain("pitr-emergency-drill-runbook");
    expect(llmsText).not.toContain("stage12-quantity-unit-algebra");
  });

  test("portal: visual blocks persist through record actions and stay private in drafts", async ({ page }) => {
    await signIn(page);
    await submit(page, "portal.page.create", "portal.page", "PAGE-DRAFT", { site: "SITE-MAIN", slug: "preview", title: "Preview" }, 0);
    await page.goto("/ontology/objects/portal.page/PAGE-DRAFT/blocks");
    await page.getByRole("button", { name: /Add block|添加区块/ }).click();
    const body = page.getByRole("textbox", { name: /Lead prose|导语正文/ });
    await body.fill("Private preview");
    await body.blur();
    await expect.poll(async () => page.evaluate(async () => {
      const session = JSON.parse(sessionStorage.getItem("platform:session")!);
      const answer = await fetch("/v1/record-sets/portal.page/PAGE-DRAFT/sections", {
        headers: { Authorization: "Bearer " + session.token, "Platform-Tenant": session.tenant },
      });
      return (await answer.json()).records[0]?.revision;
    })).toBe(2);
    await page.reload();
    await expect(page.getByText("Private preview", { exact: true })).toBeVisible();
    expect((await page.request.get("/v1/public/portal/pages/preview")).status()).toBe(404);

    await submit(page, "portal.article.create", "portal.article", "DOC-DRAFT", {
      docspace: "DSP-INTERNAL", slug: "guide", title: "Guide", visibility: "internal", body: "## Overview\n\nExample",
    }, 0);
    await page.goto("/ontology/objects/portal.article/DOC-DRAFT/blocks");
    await page.getByRole("button", { name: /^(Edit blocks|编辑区块)$/ }).click();
    await page.getByRole("button", { name: /Add block|添加区块/ }).click();
    await expectRevision(page, 2);
    const block = page.getByRole("textbox", { name: /Block content|区块内容/ });
    await block.fill("Private article");
    await block.blur();
    await expectRevision(page, 3);
    await page.reload();
    await expect(page.getByText("Private article", { exact: true })).toBeVisible();
    expect((await page.request.get("/v1/public/portal/docs/sre-internal/guide")).status()).toBe(404);
  });

  test("portal: K81/K82 isolation hides internal and in-review drafts until non-author activation and evicts on withdrawal", async ({ page }) => {
    const internalDoc = await page.request.get("/v1/public/portal/docs/sre-internal/pitr-emergency-drill-runbook");
    expect(internalDoc.status()).toBe(404);

    const reviewDocBefore = await page.request.get("/v1/public/portal/docs/architecture/stage12-quantity-unit-algebra");
    expect(reviewDocBefore.status()).toBe(404);

    const internalSearch = await page.request.get("/v1/public/portal/search?q=quarantine");
    expect(internalSearch.status()).toBe(200);
    const internalHits = (await internalSearch.json()) as { hits: { document: string }[] };
    expect(internalHits.hits.some((h) => h.document.includes("ART-007"))).toBe(false);

    await signIn(page, "admin-1 · acceptance");
    await submit(page, "portal.article.activate", "portal.article", "ART-008", {}, 2);

    const reviewDocAfter = await page.request.get("/v1/public/portal/docs/architecture/stage12-quantity-unit-algebra");
    expect(reviewDocAfter.status()).toBe(200);

    await submit(page, "portal.article.withdraw", "portal.article", "ART-008", {}, 3);
    const withdrawnDoc = await page.request.get("/v1/public/portal/docs/architecture/stage12-quantity-unit-algebra");
    expect(withdrawnDoc.status()).toBe(404);
  });

  test("portal: K83 public inquiry intake settles idempotently into workspace records alongside active editorial steward", async ({ page }) => {
    const idemKey = `e2e-portal-inq-${Date.now()}`;
    const body = {
      pageSlug: "pricing",
      name: "Evelyn Zhao",
      email: "evelyn.zhao@kestrel-industrial.example",
      company: "Kestrel Industrial",
      message: "Evaluating air-gapped VPC cluster for 850 manufacturing operators.",
      source: "portal",
    };

    const first = await page.request.post("/v1/public/portal/inquiries", {
      headers: { "Idempotency-Key": idemKey },
      data: body,
    });
    expect(first.status()).toBe(200);
    const firstAns = (await first.json()) as { id: string };
    expect(firstAns.id).toMatch(/^INQ-/);

    const replay = await page.request.post("/v1/public/portal/inquiries", {
      headers: { "Idempotency-Key": idemKey },
      data: body,
    });
    expect(replay.status()).toBe(200);
    const replayAns = (await replay.json()) as { id: string };
    expect(replayAns.id).toBe(firstAns.id);

    await signIn(page, "admin-1 · acceptance");
    const check = await page.evaluate(async (inqId) => {
      const session = JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string };
      const headers = { Authorization: `Bearer ${session.token}`, "Platform-Tenant": session.tenant };
      const [inq, dlg] = await Promise.all([
        fetch(`/v1/records/portal.inquiry/${encodeURIComponent(inqId)}`, { headers }).then((r) => r.json()),
        fetch("/v1/records/agent.delegation/DLG-PORTAL-STEWARD", { headers }).then((r) => r.json()),
      ]);
      return {
        email: inq.values?.email,
        dlgState: dlg.values?.state,
        dlgName: dlg.values?.name,
      };
    }, firstAns.id);

    expect(check.email).toBe("evelyn.zhao@kestrel-industrial.example");
    expect(check.dlgName).toBe("portal-editorial-steward");
    expect(check.dlgState).toBe("active");
  });

  test("portal: draft from product metadata, refine, confirm and reopen after a manual edit", async ({ page }) => {
    const prompts: string[] = [];
    const model = createServer(async (request, response) => {
      let input = "";
      for await (const chunk of request) input += chunk;
      const { messages } = JSON.parse(input);
      const prompt = messages.at(-1).content;
      prompts.push(prompt);
      const { request: instruction } = JSON.parse(prompt);
      const title = instruction === "First" ? "Customer workflows" : "Keep every deal moving";
      const content = JSON.stringify({
        title, summary: "From leads to follow-up", slug: "ai-demo",
        blocks: instruction === "Invalid" ? [{ kind: "script", body: "unknown" }]
          : instruction === "Guide" ? [{ kind: "heading", body: "First steps" }, { kind: "list", body: "Qualify a lead\nAdd a contact" }]
          : [{ kind: "hero", title, body: "Assign the next step." }, {
            kind: "faq", title: "Questions", items: [{ title: "Where do I start?", description: "Open your pipeline." }],
          }],
      });
      response.writeHead(200, { "Content-Type": "application/json" });
      response.end(JSON.stringify({ model: "writer", choices: [{ finish_reason: "stop", message: { role: "assistant", content } }],
        usage: { prompt_tokens: 120, completion_tokens: 80 } }));
    });
    await new Promise<void>(resolve => model.listen(Number(process.env.PLATFORM_TRUNK_MODEL_PORT), "127.0.0.1", resolve));
    try {
      await signIn(page);
      await submit(page, "ai.provider.add", "ai.provider", "script", {
        kind: "local", baseUrl: `http://127.0.0.1:${process.env.PLATFORM_TRUNK_MODEL_PORT}/v1`, wire: "openai",
      });
      await submit(page, "ai.model.enable", "ai.model", "script/writer", { access: "everyone" });
      await submit(page, "platform.setting.set", "platform.setting", "ai/app-model", { value: "script/writer" });
      await page.goto("/ontology/objects/portal.page");
      const open = page.getByRole("button", { name: /Draft with AI|AI 起草/ });
      await open.click();
      const dialog = page.getByRole("dialog");
      const ask = async (text: string) => {
        const box = dialog.locator('[contenteditable="true"]').last();
        await box.fill(text);
        await box.press("Enter");
      };
      await dialog.getByRole("button", { name: /Product (Xinger|Xirang|Platform|Portal)|产品 .*(形而|息壤|门户|Platform)/ }).click();
      await page.getByRole("option", { name: /CRM|客户关系/ }).first().click();
      await ask("Invalid");
      await expect(dialog.getByText(/invalid layout|模型返回的结构/)).toBeVisible();
      const save = dialog.getByRole("button", { name: /Create draft|创建草稿/ });
      await expect(save).toBeDisabled();
      await ask("First");
      await expect(dialog.getByRole("heading", { name: "Customer workflows" })).toBeVisible();
      expect(prompts.at(-1)).toMatch(/Leads with response times|线索跟进/);
      await ask("Shorter");
      await expect(dialog.getByRole("heading", { name: "Keep every deal moving" })).toBeVisible();
      expect(prompts.at(-1)).toContain("Customer workflows");
      await save.click();
      await expect(page).toHaveURL(/\/blocks$/);
      await expect(page.getByText("Open your pipeline.")).toBeVisible();
      expect((await page.request.get("/v1/public/portal/pages/ai-demo")).status()).toBe(404);

      await page.goto("/ontology/objects/portal.article");
      await open.click();
      await ask("Guide");
      await expect(dialog.getByRole("heading", { name: "First steps" })).toBeVisible();
      await save.click();
      await expect(page).toHaveURL(/\/blocks$/);
      await page.getByRole("button", { name: /^(Edit blocks|编辑区块)$/ }).click();
      await page.getByRole("button", { name: /^(Edit block|编辑区块) 1$/ }).click();
      const heading = page.getByRole("textbox", { name: /Block content|区块内容/ });
      await heading.fill("A manual heading");
      await heading.blur();
      await expectRevision(page, 2);
      await page.reload();
      await page.getByRole("button", { name: /Revise with AI|用 AI 修改/ }).click();
      await expect(dialog.getByRole("heading", { name: "A manual heading" })).toBeVisible();
      await ask("Guide");
      await expect(dialog.getByRole("heading", { name: "First steps" })).toBeVisible();
      expect(prompts.at(-1)).toContain("A manual heading");
      await dialog.getByRole("button", { name: /Apply to draft|应用到草稿/ }).click();
      await expectRevision(page, 3);
    } finally {
      model.close();
    }
  });
});
