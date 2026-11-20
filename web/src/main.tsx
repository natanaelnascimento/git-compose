import React, { useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import { APIError, explain, request } from "./api";
import type {
  Definition,
  Inspection,
  Job,
  Recovery,
  Revision,
  Scope,
  Session,
} from "./types";
import "./style.css";

const endpoint = (scope: Scope) =>
  `/web/api/v1/repositories/${encodeURIComponent(scope.repository)}/compositions/${encodeURIComponent(scope.composition)}`;
const date = (value: string) => new Date(value).toLocaleString("pt-BR");
const jobState: Record<string, string> = {
  queued: "Na fila",
  running: "Em execução",
  completed: "Concluído",
  needs_inspection: "Exige inspeção",
};

function Mark() {
  return (
    <svg aria-hidden="true" viewBox="0 0 32 32" className="mark">
      <path d="M8 6v9c0 6 16 2 16 11M24 6v3c0 8-16 6-16 17" />
      <circle cx="8" cy="6" r="3" />
      <circle cx="24" cy="6" r="3" />
      <circle cx="8" cy="26" r="3" />
    </svg>
  );
}
function Brand() {
  return (
    <div className="brand">
      <Mark />
      <span>
        git compose<small>BANCADA DE COMPOSIÇÃO</small>
      </span>
    </div>
  );
}
function Badge({
  children,
  tone = "",
}: {
  children: React.ReactNode;
  tone?: string;
}) {
  return <span className={`badge ${tone}`}>{children}</span>;
}
function SHA({ value, label }: { value?: string; label: string }) {
  const [copied, setCopied] = useState(false);
  const [failed, setFailed] = useState(false);
  return value ? (
    <span className="sha">
      <code title={value}>{value.slice(0, 12)}</code>
      <button
        className="copy"
        aria-label={`Copiar SHA ${label}`}
        title={value}
        onClick={async () => {
          try {
            await navigator.clipboard.writeText(value);
            setCopied(true);
            setFailed(false);
          } catch {
            setFailed(true);
          }
        }}
      >
        {copied ? "Copiado" : "Copiar"}
      </button>
      {failed && <code className="full-sha">{value}</code>}
    </span>
  ) : (
    <span className="muted">Sem snapshot</span>
  );
}

function App() {
  const [session, setSession] = useState<Session | null>(null);
  const [checking, setChecking] = useState(true);
  const [error, setError] = useState("");
  useEffect(() => {
    request<Session>("/web/session")
      .then(setSession)
      .catch((error) => {
        if (!(error instanceof APIError && error.status === 401))
          setError(explain(error));
      })
      .finally(() => setChecking(false));
  }, []);
  async function signOut() {
    if (!session) return;
    try {
      await request("/web/session", {
        method: "DELETE",
        headers: { "X-CSRF-Token": session.csrf },
      });
      setSession(null);
      setError("");
    } catch (error) {
      if (error instanceof APIError && error.status === 401) setSession(null);
      setError(explain(error));
    }
  }
  if (checking)
    return (
      <main className="login">
        <Brand />
        <p role="status">Consultando sua sessão…</p>
      </main>
    );
  if (!session)
    return (
      <Login
        error={error}
        onLogin={(value) => {
          setSession(value);
          setError("");
        }}
      />
    );
  return (
    <Workspace
      session={session}
      onExpired={() => {
        setSession(null);
        setError("Sua sessão terminou. Entre novamente.");
      }}
      onSignOut={signOut}
      sessionError={error}
    />
  );
}

function Login({
  error,
  onLogin,
}: {
  error: string;
  onLogin: (session: Session) => void;
}) {
  const [message, setMessage] = useState(error);
  const [busy, setBusy] = useState(false);
  return (
    <main className="login">
      <Brand />
      <section className="login-panel">
        <p className="eyebrow">ACESSO DO OPERADOR</p>
        <h1>
          Seu conjunto de branches.
          <br />
          Uma revisão de cada vez.
        </h1>
        <p className="muted">
          Inspecione a composição e escolha o que publicar.
        </p>
        <form
          onSubmit={async (event) => {
            event.preventDefault();
            setBusy(true);
            setMessage("");
            const input = event.currentTarget.elements.namedItem(
              "token",
            ) as HTMLInputElement;
            const token = input.value;
            input.value = "";
            try {
              onLogin(
                await request<Session>("/web/session", {
                  method: "POST",
                  body: JSON.stringify({ token }),
                }),
              );
            } catch (error) {
              setMessage(explain(error));
            } finally {
              setBusy(false);
            }
          }}
        >
          <label htmlFor="token">Chave de acesso web</label>
          <input
            id="token"
            name="token"
            type="password"
            autoComplete="off"
            required
            autoFocus
          />
          <p className="hint">
            Use a chave fornecida pelo responsável pela instalação.
          </p>
          <button className="primary" disabled={busy}>
            {busy ? "Entrando…" : "Entrar na bancada →"}
          </button>
        </form>
        {message && (
          <p role="alert" className="alert">
            {message}
          </p>
        )}
      </section>
      <p className="login-foot">Composições rastreáveis. Fontes preservadas.</p>
    </main>
  );
}

function Workspace({
  session,
  onExpired,
  onSignOut,
  sessionError,
}: {
  session: Session;
  onExpired: () => void;
  onSignOut: () => void;
  sessionError: string;
}) {
  const [scopes, setScopes] = useState<Scope[] | null>(null);
  const [selected, setSelected] = useState(0);
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    request<Scope[] | null>("/web/api/v1/scopes", { signal: controller.signal })
      .then((value) => setScopes(value ?? []))
      .catch((error) => {
        if (controller.signal.aborted) return;
        if (error instanceof APIError && error.status === 401) onExpired();
        else setError(explain(error));
      });
    return () => controller.abort();
  }, [attempt]);
  return (
    <div className="app">
      <a href="#workspace" className="skip">
        Pular para a composição
      </a>
      <aside className="sidebar">
        <Brand />
        <p className="nav-label">COMPOSIÇÕES</p>
        <nav aria-label="Composições autorizadas">
          {scopes?.map((scope, index) => (
            <button
              key={`${scope.repository}/${scope.composition}`}
              className={`scope ${selected === index ? "active" : ""}`}
              aria-current={selected === index ? "page" : undefined}
              onClick={() => setSelected(index)}
            >
              <small>{scope.repository}</small>
              <span>{scope.composition}</span>
            </button>
          ))}
        </nav>
        <div className="sidebar-foot">
          <span className="connection-dot" /> Sessão de operador
          <button className="signout" onClick={onSignOut}>
            Sair da sessão ↗
          </button>
        </div>
      </aside>
      <main id="workspace" className="workspace">
        <header className="topbar">
          <span>
            REPOSITÓRIOS <span aria-hidden="true">/</span>{" "}
            {scopes?.[selected]?.repository ?? "BANCADA"}
          </span>
          <span>Git Compose</span>
        </header>
        {sessionError && (
          <p className="alert" role="alert">
            {sessionError}
          </p>
        )}
        {!scopes && !error && (
          <p className="empty" role="status">
            Consultando composições autorizadas…
          </p>
        )}
        {error && (
          <div className="empty">
            <p role="alert">{error}</p>
            <button
              onClick={() => {
                setError("");
                setAttempt(attempt + 1);
              }}
            >
              Tentar consultar novamente
            </button>
          </div>
        )}
        {scopes?.length === 0 && (
          <section className="empty">
            <h1>Nenhuma composição autorizada</h1>
            <p>
              Peça ao operador que registre uma composição e autorize seu acesso
              nesta instalação.
            </p>
          </section>
        )}
        {scopes?.[selected] && (
          <Bench
            key={`${scopes[selected].repository}/${scopes[selected].composition}`}
            scope={scopes[selected]}
            session={session}
            onExpired={onExpired}
          />
        )}
      </main>
    </div>
  );
}

function Bench({
  scope,
  session,
  onExpired,
}: {
  scope: Scope;
  session: Session;
  onExpired: () => void;
}) {
  const [data, setData] = useState<{
    inspection: Inspection;
    jobs: Job[];
    recovery: Recovery;
    at: string;
  } | null>(null);
  const [revisionId, setRevisionId] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [confirm, setConfirm] = useState<"promote" | "reconcile" | null>(null);
  const [pending, setPending] = useState<{
    id: string;
    action: string;
    job?: Job;
    unknown?: boolean;
  } | null>(null);
  const [sending, setSending] = useState(false);
  const alive = useRef(true);
  const generation = useRef(0);
  useEffect(() => {
    alive.current = true;
    void load();
    return () => {
      alive.current = false;
      generation.current++;
    };
  }, []);
  function fail(error: unknown) {
    if (error instanceof APIError && error.status === 401) onExpired();
    else setError(explain(error));
  }
  async function load() {
    const current = ++generation.current;
    setLoading(true);
    setConfirm(null);
    try {
      const [inspection, jobs, recovery] = await Promise.all([
        request<Inspection>(endpoint(scope)),
        request<Job[] | null>(`${endpoint(scope)}/jobs`),
        request<Recovery>(`${endpoint(scope)}/recovery`),
      ]);
      if (!alive.current || current !== generation.current) return;
      if (
        !inspection.version ||
        !inspection.state?.definitions?.[scope.composition] ||
        !inspection.state.revisions ||
        !inspection.state.targets ||
        !inspection.observedRefs ||
        (jobs !== null && !Array.isArray(jobs))
      )
        throw new APIError(502, "invalid_response");
      setData({
        inspection,
        jobs: jobs ?? [],
        recovery,
        at: new Date().toISOString(),
      });
      setError("");
    } catch (error) {
      if (alive.current && current === generation.current) fail(error);
    } finally {
      if (alive.current && current === generation.current) setLoading(false);
    }
  }
  const definition = data?.inspection.state.definitions[scope.composition];
  const revisions = Object.values(data?.inspection.state.revisions ?? {}).sort(
    (a, b) =>
      b.report.finishedAt.localeCompare(a.report.finishedAt) ||
      b.id.localeCompare(a.id),
  );
  const revision =
    revisions.find((item) => item.id === revisionId) ??
    revisions.find((item) => item.definitionVersion === definition?.version) ??
    revisions[0];
  const published = data?.inspection.state.targets[scope.target];
  const publicationRevision =
    published && data?.inspection.state.revisions[published.revision];
  const active = data?.jobs.some((job) =>
    ["queued", "running"].includes(job.state),
  );
  const blocked =
    data?.jobs.some(
      (job) => job.state === "needs_inspection" && !job.inspectionVersion,
    ) ||
    (data?.recovery.backupId && !data.recovery.inspectionVersion);
  const uncertain = pending?.unknown;
  const inFlight =
    pending &&
    !pending.unknown &&
    (!pending.job || ["queued", "running"].includes(pending.job.state));
  const disabled =
    loading ||
    !!error ||
    sending ||
    !!active ||
    !!blocked ||
    !!uncertain ||
    !!inFlight;
  const targetDiverged =
    published &&
    data?.inspection.observedRefs[`refs/heads/${scope.target}`] !==
      published.commit;
  const promotable =
    !targetDiverged &&
    revision?.report.state === "ready" &&
    revision.report.preserved &&
    revision.definitionVersion === definition?.version &&
    published?.revision !== revision.id;

  async function receive(job: Job) {
    if (!alive.current) return;
    setPending({ id: job.id, action: job.action, job });
    if (job.state !== "queued" && job.state !== "running") {
      setNotice(
        job.state === "needs_inspection"
          ? "Pedido exige inspeção. Confira o resultado antes de decidir outra operação."
          : "Pedido concluído. Confira o resultado e a revisão publicada.",
      );
      await load();
    }
  }
  async function consult() {
    if (!pending) return;
    setSending(true);
    try {
      await receive(
        await request<Job>(
          `/web/api/v1/jobs/${encodeURIComponent(pending.id)}`,
        ),
      );
    } catch (error) {
      if (alive.current) {
        fail(error);
        setPending((value) => value && { ...value, unknown: true });
      }
    } finally {
      if (alive.current) setSending(false);
    }
  }
  useEffect(() => {
    if (
      !pending?.job ||
      !["queued", "running"].includes(pending.job.state) ||
      pending.unknown
    )
      return;
    const timer = window.setTimeout(() => {
      void consult();
    }, 1500);
    return () => window.clearTimeout(timer);
  }, [pending]);
  async function operate(action: "promote" | "reconcile") {
    if (!data || disabled || (action === "promote" && !promotable)) return;
    const id = crypto.randomUUID();
    const body =
      action === "promote"
        ? { revision: revision!.id, expected: data.inspection.version }
        : {};
    setConfirm(null);
    setSending(true);
    setNotice("");
    setPending({ id, action });
    try {
      await receive(
        await request<Job>(`${endpoint(scope)}/${action}`, {
          method: "POST",
          headers: { "X-CSRF-Token": session.csrf, "Idempotency-Key": id },
          body: JSON.stringify(body),
        }),
      );
    } catch (error) {
      if (!alive.current) return;
      // Any lost response keeps the original identity. Only GET may be retried.
      fail(error);
      const rejected =
        error instanceof APIError &&
        ((error.status >= 400 && error.status < 500) ||
          error.code === "capacity_exceeded");
      setPending(rejected ? null : { id, action, unknown: true });
    } finally {
      if (alive.current) setSending(false);
    }
  }
  return (
    <div className="bench">
      <div className="page-heading">
        <div>
          <p className="eyebrow">COMPOSIÇÃO / {scope.repository}</p>
          <h1>{scope.composition}</h1>
          <p className="subtitle">
            Inspecione as fontes. Compare as revisões. Decida quando publicar.
          </p>
        </div>
        <button onClick={load} disabled={loading || sending}>
          {loading ? "Consultando…" : "↻ Atualizar inspeção"}
        </button>
      </div>
      <div className="observation">
        <span className={`connection-dot ${error ? "offline" : ""}`} />
        <span>
          {loading
            ? "Consultando o Git remoto"
            : error
              ? "Consulta indisponível · ações pausadas"
              : "Inspeção do Git remoto"}
          {data && ` · ${date(data.at)}`}
        </span>
        {data && <SHA value={data.inspection.version} label="do controle" />}
      </div>
      {error && (
        <p className="alert" role="alert">
          {error}{" "}
          {data && "A revisão exibida é da última consulta bem-sucedida."}
        </p>
      )}
      {notice && (
        <p className="notice" role="status">
          {notice}
        </p>
      )}
      {blocked && (
        <div className="alert">
          <strong>Inspeção necessária</strong>
          <p>
            Há uma operação incerta ou recuperação pendente. Confira o histórico
            e siga o procedimento de inspeção com o operador antes de retomar.
          </p>
        </div>
      )}
      {pending && (
        <section className="operation" aria-label="Pedido enviado">
          <span>
            {pending.action === "promote" ? "Promoção" : "Reconciliação"} ·{" "}
            {pending.unknown
              ? "Resposta não confirmada"
              : pending.job
                ? jobState[pending.job.state]
                : "Enviando pedido…"}
          </span>
          <code>{pending.id}</code>
          {pending.unknown && (
            <button onClick={consult} disabled={sending}>
              Consultar este pedido
            </button>
          )}
        </section>
      )}
      {!data && (
        <p className="empty" role="status">
          {loading
            ? "Lendo a definição e as revisões preservadas…"
            : "Nenhuma inspeção disponível."}
        </p>
      )}
      {data && definition && (
        <>
          <div className="bench-grid">
            <section className="panel definition">
              <div className="section-heading">
                <p className="eyebrow">01 / DEFINIÇÃO</p>
                <Badge>
                  {definition.mode === "automatic"
                    ? "Promoção automática"
                    : "Promoção manual"}
                </Badge>
              </div>
              <h2>Ordem da composição</h2>
              <p className="hint">
                Base explícita e fontes na ordem declarada.
              </p>
              <div className="base-row">
                <span className="track-node">B</span>
                <div>
                  <small>BASE</small>
                  <strong>{definition.definition.base}</strong>
                  <SHA
                    value={
                      revision?.report.snapshot.inputs[0]?.name ===
                      definition.definition.base
                        ? revision?.report.snapshot.inputs[0].sha
                        : undefined
                    }
                    label="da base"
                  />
                </div>
              </div>
              <ol className="sources">
                {definition.definition.sources.map((source, index) => {
                  const input = revision?.report.snapshot.inputs[index + 1];
                  const step = revision?.report.steps.find(
                    (step) => step.input.name === source,
                  );
                  const compatible =
                    revision?.definitionVersion === definition.version;
                  return (
                    <li key={source}>
                      <span
                        className={`track-node ${compatible && step?.state === "conflict" ? "conflict" : ""}`}
                      >
                        {index + 1}
                      </span>
                      <div>
                        <strong>{source}</strong>
                        <span className="source-state">
                          {!compatible
                            ? "Snapshot de outra definição"
                            : step?.state === "conflict"
                              ? "Conflito · resolução necessária"
                              : step?.state === "merged"
                                ? "Mesclada"
                                : step?.state === "unchanged"
                                  ? "Já integrada no snapshot"
                                  : step?.state === "resolved"
                                    ? "Resolução incorporada"
                                    : "Não aplicada"}
                        </span>
                        <SHA
                          value={input?.name === source ? input.sha : undefined}
                          label={`da fonte ${index + 1}`}
                        />
                      </div>
                    </li>
                  );
                })}
              </ol>
              {definition.definition.sources.length === 0 && (
                <p className="empty compact">
                  Sem fontes adicionais. Esta composição acompanha somente a
                  base.
                </p>
              )}
              <p className="snapshot-note">
                SHAs capturados na revisão selecionada; não representam uma nova
                consulta das branches.
              </p>
              <div className="target">
                <small>DESTINO DA PUBLICAÇÃO</small>
                <code>{scope.target}</code>
              </div>
            </section>
            <section className="panel comparison">
              <p className="eyebrow">02 / REVISÕES</p>
              <h2>Da candidata à publicação</h2>
              <p className="hint">
                Preparar uma revisão preserva a publicação anterior.
              </p>
              <div className="published">
                <div className="section-heading">
                  <h3>Revisão publicada</h3>
                  <Badge tone="success">
                    {published ? "Publicada" : "Sem publicação"}
                  </Badge>
                </div>
                {published ? (
                  <>
                    <strong className="revision-name">
                      {published.revision}
                    </strong>
                    <SHA value={published.commit} label="da publicação" />
                    {data.inspection.observedRefs[
                      `refs/heads/${scope.target}`
                    ] !== published.commit && (
                      <p className="alert">
                        A ponta observada diverge da publicação registrada.
                        Inspecione antes de promover.
                      </p>
                    )}
                    <p className="hint">
                      {publicationRevision
                        ? `Preservada em ${date(publicationRevision.report.finishedAt)}`
                        : "Registro canônico da publicação."}
                    </p>
                  </>
                ) : (
                  <p className="muted">
                    Nenhuma revisão foi promovida para este destino.
                  </p>
                )}
              </div>
              <div className="candidate">
                <div className="section-heading">
                  <h3>Candidata selecionada</h3>
                  <Badge
                    tone={
                      revision?.report.state === "awaiting_resolution"
                        ? "warning"
                        : ""
                    }
                  >
                    {revision?.report.state === "ready"
                      ? "Pronta e preservada"
                      : revision
                        ? "Conflito preservado"
                        : "Sem candidata"}
                  </Badge>
                </div>
                {revisions.length > 0 && (
                  <>
                    <label htmlFor="revision">Revisão para inspecionar</label>
                    <select
                      id="revision"
                      value={revision?.id ?? ""}
                      disabled={sending || !!inFlight}
                      onChange={(event) => {
                        setRevisionId(event.target.value);
                        setConfirm(null);
                      }}
                    >
                      {revisions.map((item) => (
                        <option key={item.id} value={item.id}>
                          {item.id}
                          {item.definitionVersion !== definition.version
                            ? " · definição antiga"
                            : ""}
                          {published?.revision === item.id
                            ? " · publicada"
                            : ""}
                        </option>
                      ))}
                    </select>
                    <SHA
                      value={revision?.report.resultCommit}
                      label="da candidata"
                    />
                    {revision && (
                      <RevisionDetails
                        revision={revision}
                        definition={definition}
                        publishedRevision={publicationRevision}
                      />
                    )}
                  </>
                )}
                {!revision && (
                  <p className="muted">
                    Reconcilie a composição para preparar sua primeira
                    candidata.
                  </p>
                )}
                <div className="actions">
                  <button
                    className="primary"
                    disabled={disabled || !promotable}
                    onClick={() => setConfirm("promote")}
                  >
                    Promover candidata →
                  </button>
                  <button
                    disabled={disabled}
                    onClick={() => setConfirm("reconcile")}
                  >
                    {definition.mode === "automatic"
                      ? "Reconciliar e aplicar política automática"
                      : "Preparar / reconciliar"}
                  </button>
                </div>
                {confirm && (
                  <div
                    className="confirm"
                    role="region"
                    aria-label="Confirmar operação"
                  >
                    <h4>
                      {confirm === "promote"
                        ? "Confirmar promoção"
                        : "Confirmar reconciliação"}
                    </h4>
                    <p>
                      {confirm === "promote"
                        ? `Publicar a revisão ${revision?.id} em ${scope.target}.`
                        : definition.mode === "automatic"
                          ? "A política desta composição permite publicar automaticamente uma revisão elegível."
                          : "Preparar ou reutilizar uma candidata. A publicação continuará manual."}
                    </p>
                    <p className="hint">
                      A versão consultada será validada pelo servidor. Mudanças
                      concorrentes podem recusar a operação.
                    </p>
                    <div className="actions">
                      <button
                        className="primary"
                        onClick={() => operate(confirm)}
                        disabled={disabled}
                      >
                        Confirmar{" "}
                        {confirm === "promote" ? "promoção" : "reconciliação"}
                      </button>
                      <button onClick={() => setConfirm(null)}>Cancelar</button>
                    </div>
                  </div>
                )}
              </div>
            </section>
          </div>
          <section className="history">
            <div className="section-heading">
              <div>
                <p className="eyebrow">03 / ATIVIDADE</p>
                <h2>Pedidos recentes</h2>
              </div>
              <span className="hint">Até 50 pedidos por composição</span>
            </div>
            {data.jobs.length === 0 ? (
              <p className="muted">
                Nenhum pedido registrado nesta instalação.
              </p>
            ) : (
              <ul className="job-list">
                {data.jobs.map((job) => (
                  <li key={job.id}>
                    <div>
                      <strong>
                        {job.action === "promote"
                          ? "Promoção"
                          : "Reconciliação"}
                      </strong>
                      <code>{job.id}</code>
                      <time dateTime={job.updatedAt}>
                        {date(job.updatedAt)}
                      </time>
                    </div>
                    <Badge
                      tone={job.state === "needs_inspection" ? "warning" : ""}
                    >
                      {jobState[job.state] ?? job.state}
                      {job.inspectionVersion ? " · inspecionado" : ""}
                    </Badge>
                    {job.result?.failure && (
                      <p className="job-error">{job.result.failure.message}</p>
                    )}
                    {job.result?.reconciliation?.changes
                      ?.filter((change) => change.state === "missing")
                      .map((change) => (
                        <p key={change.name} className="job-error">
                          Fonte ausente: {change.name} ·{" "}
                          {change.integration === "integrated"
                            ? "integração comprovada na rodada"
                            : "integração não comprovada"}
                        </p>
                      ))}
                  </li>
                ))}
              </ul>
            )}
          </section>
        </>
      )}
    </div>
  );
}

function RevisionDetails({
  revision,
  definition,
  publishedRevision,
}: {
  revision: Revision;
  definition: Definition;
  publishedRevision?: Revision;
}) {
  const conflict = revision.report.steps.find(
    (step) => step.state === "conflict",
  );
  const before = publishedRevision?.report.snapshot.inputs ?? [];
  const after = revision.report.snapshot.inputs;
  const changed = after
    .filter((input) => {
      const old = before.find((old) => old.name === input.name);
      return old?.sha !== input.sha || old?.position !== input.position;
    })
    .map((input) => input.name);
  changed.push(
    ...before
      .filter((input) => !after.some((current) => current.name === input.name))
      .map((input) => `${input.name} (removida)`),
  );
  return (
    <>
      <p className="hint">
        Snapshot capturado em {date(revision.report.snapshot.observedAt)}.
      </p>
      {revision.definitionVersion !== definition.version && (
        <p className="alert">
          Definição antiga. Prepare outra candidata antes de promover.
        </p>
      )}
      {publishedRevision && changed.length > 0 && (
        <p className="changes">Mudanças no snapshot: {changed.join(", ")}.</p>
      )}
      {conflict && (
        <div className="conflict-details">
          <strong>Resolução necessária em {conflict.input.name}</strong>
          <p>
            Resolva e retome o checkpoint pela CLI. A publicação anterior
            permanece.
          </p>
          <ul>
            {conflict.conflicts?.map((file) => (
              <li key={file}>
                <code>{file}</code>
              </li>
            ))}
          </ul>
        </div>
      )}
      {!conflict && (
        <p className="hint">
          A elegibilidade final e a concorrência são verificadas ao promover.
        </p>
      )}
      <details>
        <summary>Ver snapshot completo</summary>
        <ol>
          {revision.report.snapshot.inputs.map((input) => (
            <li key={input.position}>
              <strong>
                {input.position === 0 ? "Base" : `Fonte ${input.position}`} ·{" "}
                {input.name}
              </strong>
              <code className="full-sha">{input.sha}</code>
            </li>
          ))}
        </ol>
        {revision.report.resultTree && (
          <p>
            Árvore{" "}
            <code className="full-sha">{revision.report.resultTree}</code>
          </p>
        )}
      </details>
    </>
  );
}

createRoot(document.getElementById("root")!).render(<App />);
