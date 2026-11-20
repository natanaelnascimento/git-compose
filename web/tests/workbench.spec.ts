import { expect, test, type Page } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";

const sha = (letter: string) => letter.repeat(40);
const scope = {
  repository: "financeiro",
  composition: "hml-01-financeiro",
  target: "compose/hml-01/financeiro",
};
const now = "2026-11-20T12:00:00Z";
const definition = {
  version: "definition-02",
  mode: "manual",
  target: scope.target,
  definition: {
    id: scope.composition,
    base: "main",
    sources: [
      "feature/cadastro-unificado-de-clientes-e-responsaveis",
      "feature/pagamentos",
    ],
  },
};
function revision(id: string, letter: string) {
  return {
    id,
    definitionVersion: definition.version,
    definition,
    report: {
      state: "ready",
      preserved: true,
      resultCommit: sha(letter),
      resultTree: sha("e"),
      finishedAt: now,
      snapshot: {
        observedAt: now,
        definitionDigest: "sha256:example",
        inputs: [
          { name: "main", sha: sha("a"), position: 0 },
          ...definition.definition.sources.map((name, i) => ({
            name,
            sha: sha(i ? "c" : letter),
            position: i + 1,
          })),
        ],
      },
      steps: definition.definition.sources.map((name, i) => ({
        input: { name, sha: sha(i ? "c" : letter), position: i + 1 },
        state: "merged",
        conflicts: [] as string[],
      })),
    },
  };
}
async function fixture(page: Page) {
  const state = {
    loggedIn: true,
    offline: false,
    empty: false,
    missing: false,
    conflict: false,
    stale: false,
    reject: false,
    unknown: false,
    databaseLoss: false,
    malformed: false,
    delayedScope: false,
    second: false,
  };
  const operations: { body: Record<string, string>; key: string }[] = [];
  let published = false;
  let jobID = "";
  await page.route("**/web/**", async (route) => {
    const req = route.request(),
      url = new URL(req.url()),
      path = url.pathname;
    const send = (value: unknown, status = 200) =>
      route.fulfill({
        status,
        contentType: "application/json",
        body: JSON.stringify(value),
      });
    if (path === "/web/session") {
      if (req.method() === "DELETE") {
        state.loggedIn = false;
        return send({ signedOut: true });
      }
      if (req.method() === "POST") {
        state.loggedIn = true;
        return send({ csrf: "csrf-example", expiresAt: now });
      }
      return state.loggedIn
        ? send({ csrf: "csrf-example", expiresAt: now })
        : send({ error: "unauthorized" }, 401);
    }
    if (!state.loggedIn) return send({ error: "unauthorized" }, 401);
    if (state.offline) return route.abort("failed");
    if (state.malformed)
      return route.fulfill({
        status: 200,
        contentType: "text/html",
        body: "<h1>Proxy indisponível</h1>",
      });
    if (path.endsWith("/scopes"))
      return send(
        state.empty
          ? []
          : [
              scope,
              { ...scope, composition: "hml-02", target: "compose/hml-02" },
            ],
      );
    if (path.endsWith("/recovery")) return send({ required: false });
    if (path.endsWith("/jobs"))
      return send(
        state.missing
          ? [
              {
                id: "missing-source-job",
                action: "reconcile",
                state: "needs_inspection",
                updatedAt: now,
                result: {
                  reconciliation: {
                    changes: [
                      {
                        name: "feature/pagamentos",
                        state: "missing",
                        integration: "unknown",
                      },
                    ],
                  },
                },
              },
            ]
          : [],
      );
    if (req.method() === "POST") {
      operations.push({
        body: req.postDataJSON(),
        key: req.headers()["idempotency-key"],
      });
      jobID = operations.at(-1)!.key;
      expect(req.headers()["x-csrf-token"]).toBe("csrf-example");
      if (state.reject)
        return send({ error: "active_operation_or_key_conflict" }, 409);
      if (state.unknown) return route.abort("failed");
      if (state.databaseLoss)
        return send({ error: "database_unavailable" }, 503);
      published = true;
      return send(
        { id: jobID, action: "promote", state: "queued", updatedAt: now },
        202,
      );
    }
    if (path.includes("/v1/jobs/"))
      return send({
        id: jobID,
        action: "promote",
        state: "completed",
        updatedAt: now,
      });
    const current = revision("candidate-02", "d"),
      previous = revision("published-01", "b");
    previous.report.finishedAt = "2026-11-20T11:00:00Z";
    if (state.stale) current.definitionVersion = "definition-01";
    if (state.conflict) {
      current.report.state = "awaiting_resolution";
      current.report.resultCommit = "";
      current.report.steps[1].state = "conflict";
      current.report.steps[1].conflicts = ["src/contas a receber.go"];
    }
    const id = path.includes("/hml-02") ? "hml-02" : scope.composition;
    if (id === "hml-02") state.second = true;
    if (state.delayedScope && id === scope.composition)
      await new Promise((resolve) => setTimeout(resolve, 600));
    return send({
      version: sha("f"),
      state: {
        definitions: {
          [id]: { ...definition, definition: { ...definition.definition, id } },
        },
        revisions: { [current.id]: current, [previous.id]: previous },
        targets: {
          [id === "hml-02" ? "compose/hml-02" : scope.target]: {
            revision: published ? current.id : previous.id,
            commit: published ? sha("d") : sha("b"),
          },
        },
      },
      observedRefs: {
        [`refs/heads/${id === "hml-02" ? "compose/hml-02" : scope.target}`]:
          published ? sha("d") : sha("b"),
      },
    });
  });
  return { state, operations };
}

test("login, inspection, explicit promotion and session logout", async ({
  page,
}) => {
  const { state, operations } = await fixture(page);
  state.loggedIn = false;
  await page.goto("/");
  await page.getByLabel("Chave de acesso web").fill("web-only-operator-secret");
  await page.getByRole("button", { name: "Entrar na bancada" }).click();
  await expect(
    page.getByRole("heading", { name: scope.composition, exact: true }),
  ).toBeVisible();
  await expect(
    page
      .getByText("feature/cadastro-unificado-de-clientes-e-responsaveis", {
        exact: true,
      })
      .first(),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Promover candidata" }),
  ).toBeEnabled();
  await page.getByRole("button", { name: "Promover candidata" }).click();
  expect(operations).toHaveLength(0);
  await page
    .getByRole("button", { name: "Confirmar promoção", exact: true })
    .click();
  await expect(
    page.getByText("Pedido concluído.", { exact: false }),
  ).toBeVisible();
  expect(operations).toHaveLength(1);
  expect(operations[0].body).toEqual({
    revision: "candidate-02",
    expected: sha("f"),
  });
  await expect(page.locator(".published .revision-name")).toHaveText(
    "candidate-02",
  );
  expect(
    await page.evaluate(() => ({
      local: { ...localStorage },
      session: { ...sessionStorage },
    })),
  ).toEqual({ local: {}, session: {} });
  await page.getByRole("button", { name: "Sair da sessão" }).click();
  await expect(page.getByLabel("Chave de acesso web")).toBeVisible();
});

test("conflict, stale revision and missing source block promotion", async ({
  page,
}) => {
  const { state } = await fixture(page);
  state.conflict = true;
  await page.goto("/");
  await expect(
    page.getByText("Resolução necessária em feature/pagamentos"),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Promover candidata" }),
  ).toBeDisabled();
  await expect(page.getByText("src/contas a receber.go")).toBeVisible();
  state.conflict = false;
  state.stale = true;
  await page.reload();
  await page
    .getByLabel("Revisão para inspecionar")
    .selectOption("candidate-02");
  await expect(
    page.getByText(
      "Definição antiga. Prepare outra candidata antes de promover.",
    ),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Promover candidata" }),
  ).toBeDisabled();
  state.stale = false;
  state.missing = true;
  await page.reload();
  await expect(
    page.getByText("Fonte ausente: feature/pagamentos", { exact: false }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Promover candidata" }),
  ).toBeDisabled();
});

test("offline preserves the observed snapshot and disables writes", async ({
  page,
}) => {
  const { state } = await fixture(page);
  await page.goto("/");
  await expect(
    page.getByRole("button", { name: "Promover candidata" }),
  ).toBeEnabled();
  state.offline = true;
  await page.getByRole("button", { name: "Atualizar inspeção" }).click();
  await expect(page.getByRole("alert")).toContainText(
    "última consulta bem-sucedida",
  );
  await expect(
    page.getByRole("button", { name: "Promover candidata" }),
  ).toBeDisabled();
  await expect(page.locator(".published .revision-name")).toHaveText(
    "published-01",
  );
  state.offline = false;
  await page.getByRole("button", { name: "Atualizar inspeção" }).click();
  await expect(
    page.getByRole("button", { name: "Promover candidata" }),
  ).toBeEnabled();
  state.malformed = true;
  await page.getByRole("button", { name: "Atualizar inspeção" }).click();
  await expect(page.getByRole("alert")).toContainText("resposta incompatível");
  await expect(
    page.getByRole("button", { name: "Promover candidata" }),
  ).toBeDisabled();
});

test("concurrency rejection requires fresh inspection and never retries POST", async ({
  page,
}) => {
  const { state, operations } = await fixture(page);
  state.reject = true;
  await page.goto("/");
  await page.getByRole("button", { name: "Promover candidata" }).click();
  await page
    .getByRole("button", { name: "Confirmar promoção", exact: true })
    .click();
  await expect(page.getByRole("alert")).toContainText("Atualize a inspeção");
  await expect(
    page.getByRole("button", { name: "Promover candidata" }),
  ).toBeDisabled();
  expect(operations).toHaveLength(1);
  await page.getByRole("button", { name: "Atualizar inspeção" }).click();
  await expect(
    page.getByRole("button", { name: "Promover candidata" }),
  ).toBeEnabled();
});

for (const failure of ["network", "database"])
  test(`lost ${failure} response consults the same identity without repeating publication`, async ({
    page,
  }) => {
    const { state, operations } = await fixture(page);
    state.unknown = failure === "network";
    state.databaseLoss = failure === "database";
    await page.goto("/");
    await page.getByRole("button", { name: "Promover candidata" }).click();
    await page
      .getByRole("button", { name: "Confirmar promoção", exact: true })
      .click();
    await expect(
      page.getByText("Promoção · Resposta não confirmada"),
    ).toBeVisible();
    await page.getByRole("button", { name: "Consultar este pedido" }).click();
    await expect(
      page.getByText("Pedido concluído.", { exact: false }),
    ).toBeVisible();
    expect(operations).toHaveLength(1);
  });

test("empty scopes, expired session and scope switching", async ({ page }) => {
  const { state } = await fixture(page);
  state.empty = true;
  await page.goto("/");
  await expect(
    page.getByRole("heading", { name: "Nenhuma composição autorizada" }),
  ).toBeVisible();
  state.empty = false;
  state.delayedScope = true;
  await page.reload();
  await page
    .getByRole("button", { name: "financeiro hml-02", exact: true })
    .click();
  await expect(
    page.getByRole("heading", { name: "hml-02", exact: true }),
  ).toBeVisible();
  await expect(page.locator(".target")).toContainText("compose/hml-02");
  state.loggedIn = false;
  await page.getByRole("button", { name: "Atualizar inspeção" }).click();
  await expect(page.getByLabel("Chave de acesso web")).toBeVisible();
});

test("keyboard, accessibility and mobile layout", async ({ page }) => {
  await fixture(page);
  await page.goto("/");
  await expect(
    page.getByRole("button", { name: "Promover candidata" }),
  ).toBeEnabled();
  await page.keyboard.press("Tab");
  await expect(
    page.getByRole("link", { name: "Pular para a composição" }),
  ).toBeFocused();
  await page
    .getByRole("heading", { name: scope.composition, exact: true })
    .click();
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
  await page.screenshot({
    path: "test-results/workbench-desktop.png",
    fullPage: true,
  });
  await page.setViewportSize({ width: 390, height: 844 });
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  ).toBe(true);
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
  await page.screenshot({
    path: "test-results/workbench-mobile.png",
    fullPage: true,
  });
});
