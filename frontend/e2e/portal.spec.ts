import { expect, test } from "@playwright/test";
import { expectRevision, signIn, submit } from "./support";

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

    await page.goto("/site/solutions");
    await page.getByRole("textbox", { name: /Search packages|搜索产品包/ }).fill("crm");
    await page.getByRole("link", { name: /CRM|客户关系/ }).first().click();
    await expect(page).toHaveURL(/\/site\/package-crm$/);
    await expect(page.getByRole("heading", { level: 1 })).toContainText(/CRM|客户关系/);
    await page.goto("/site/architecture");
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
});
