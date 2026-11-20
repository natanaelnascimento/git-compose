export class APIError extends Error {
  constructor(
    public status: number,
    public code: string,
  ) {
    super(code);
  }
}

export async function request<T>(
  path: string,
  options: RequestInit = {},
): Promise<T> {
  const response = await fetch(path, {
    ...options,
    credentials: "same-origin",
    cache: "no-store",
    headers: { "Content-Type": "application/json", ...options.headers },
  });
  const data = await response.json().catch(() => {
    throw new APIError(response.ok ? 502 : response.status, "invalid_response");
  });
  if (data === null || typeof data !== "object")
    throw new APIError(502, "invalid_response");
  if (!response.ok)
    throw new APIError(response.status, data.error ?? "unavailable");
  return data as T;
}

export function explain(error: unknown): string {
  if (!(error instanceof APIError))
    return "Conexão indisponível. Confira o acesso e atualize a inspeção.";
  const messages: Record<string, string> = {
    unauthorized:
      "Sua sessão terminou ou a chave está incorreta. Entre novamente.",
    login_limited:
      "Muitas tentativas de acesso. Aguarde um minuto antes de tentar novamente.",
    origin_not_allowed:
      "Este endereço não está autorizado. Acesse a origem configurada para a interface.",
    csrf_required: "A sessão precisa ser atualizada. Saia e entre novamente.",
    inspection_required:
      "O repositório exige inspeção. Consulte as pendências e o guia de recuperação antes de iniciar outra operação.",
    capacity_exceeded:
      "O servidor atingiu o limite de capacidade. Solicite manutenção ao operador.",
    active_operation_or_key_conflict:
      "Já existe uma operação ativa ou este pedido diverge de outro registrado. Atualize a inspeção.",
    remote_unavailable_or_scope_changed:
      "Não foi possível consultar o remoto ou a composição mudou de destino. Confira o acesso e atualize a inspeção.",
    database_unavailable:
      "O servidor está indisponível. Atualize a inspeção quando a conexão voltar.",
    invalid_response:
      "O servidor retornou uma resposta incompatível. Atualize a inspeção quando o serviço estiver disponível.",
    job_not_found:
      "O pedido ainda não foi localizado. Inspecione o remoto e consulte o mesmo pedido antes de decidir uma nova operação.",
  };
  return (
    messages[error.code] ??
    "A operação não foi confirmada. Atualize a inspeção antes de decidir uma nova ação."
  );
}
