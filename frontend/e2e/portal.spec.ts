import { expect, test } from "@playwright/test";
import { signIn, submit } from "./support";

test.describe.serial("declarative public portal and same-origin knowledge base", () => {
  test("portal: public landing, live four-mode runtime sandbox, bilingual switch, and miosa-style direct markdown docs", async ({ page }) => {
    await page.goto("/welcome");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

    await page.getByRole("radio", { name: /Board|看板/ }).click();
    const transitionBtn = page.getByRole("button", { name: /^→ / }).first();
    await expect(transitionBtn).toBeVisible();
    await transitionBtn.click();
    await expect(page.getByText("rev 5")).toBeVisible();

    await page.getByRole("radio", { name: /YAML & MCP|YAML 与 MCP 工具/ }).click();
    await expect(page.getByText("revenue_opportunity_markwon")).toBeVisible();

    await page.getByRole("button", { name: /Switch language|切换语言/ }).click();
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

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
