// Automações agendadas (automations.go): tipos e ajudantes da tela de Configurações.

export interface AutoSchedule {
  kind: "cron" | "every" | "daily" | "weekly";
  cron?: string;
  every_min?: number;
  time?: string;
  days?: number[];
}

export interface AutoPrecheck {
  kind: "none" | "command" | "folder_free" | "agent_idle";
  command?: string;
  timeout_sec?: number;
}

export interface Automation {
  id: string;
  name: string;
  enabled: boolean;
  prompt: string;
  agent: string;
  shell_id: string;
  cwd?: string;
  command?: string;
  reuse?: boolean;
  schedule: AutoSchedule;
  precheck: AutoPrecheck;
  catchup_min?: number;
}

export interface AutoRun {
  id: string;
  auto_id: string;
  name: string;
  at: number;
  trigger: "agenda" | "perdida" | "manual";
  result: "ok" | "pulada" | "falhou";
  detail?: string;
  pane?: number;
}

export interface AutoView {
  enabled: boolean;
  max_per_hour: number;
  items: Automation[];
  history: AutoRun[];
  running: string[];
  next: Record<string, number>;
  shells: { id: string; label: string }[];
}

export const AUTO_AGENTS: { id: string; label: string }[] = [
  { id: "claude", label: "Claude" },
  { id: "codex", label: "Codex" },
  { id: "grok", label: "Grok" },
  { id: "gemini", label: "Gemini" },
  { id: "opencode", label: "OpenCode" },
  { id: "cursor", label: "Cursor" },
];

export const WEEKDAYS = ["dom", "seg", "ter", "qua", "qui", "sex", "sáb"];

export function newAutomation(shellId: string): Automation {
  return {
    id: "",
    name: "",
    enabled: true,
    prompt: "",
    agent: "claude",
    shell_id: shellId,
    cwd: "",
    command: "",
    reuse: false,
    schedule: { kind: "daily", time: "09:00" },
    precheck: { kind: "none" },
    catchup_min: 0,
  };
}

const two = (n: number) => String(n).padStart(2, "0");

/** Texto curto da agenda ("Todo dia às 09:00", "A cada 30 min"...). */
export function describeSchedule(s: AutoSchedule): string {
  switch (s.kind) {
    case "every":
      return `A cada ${s.every_min ?? 0} min`;
    case "daily":
      return `Todo dia às ${s.time ?? ""}`;
    case "weekly": {
      const days = [...(s.days ?? [])].sort((a, b) => a - b).map((d) => WEEKDAYS[d] ?? "?");
      return `${days.join(", ")} às ${s.time ?? ""}`;
    }
    default:
      return `Cron ${s.cron ?? ""}`;
  }
}

export function describePrecheck(p: AutoPrecheck): string {
  switch (p.kind) {
    case "command":
      return `só se "${p.command ?? ""}" sair com código 0`;
    case "folder_free":
      return "só se nenhum terminal usa a pasta";
    case "agent_idle":
      return "só se o agente dessa pasta estiver ocioso";
    default:
      return "sem checagem";
  }
}

/** "dd/mm hh:mm" no fuso local a partir de segundos Unix. */
export function formatWhen(unix: number): string {
  if (!unix) return "—";
  const d = new Date(unix * 1000);
  return `${two(d.getDate())}/${two(d.getMonth() + 1)} ${two(d.getHours())}:${two(d.getMinutes())}`;
}

export function resultLabel(r: AutoRun): string {
  const res = r.result === "ok" ? "Enviada" : r.result === "pulada" ? "Pulada" : "Falhou";
  const how = r.trigger === "manual" ? "manual" : r.trigger === "perdida" ? "perdida" : "agenda";
  return `${res} (${how})`;
}

/** Erro de formulário antes de enviar ao Studio (o Studio valida de novo). */
export function validateAutomation(a: Automation): string | null {
  if (!a.name.trim()) return "Dê um nome à automação.";
  if (!a.prompt.trim()) return "Escreva o prompt.";
  if (!a.shell_id) return "Escolha o shell.";
  const s = a.schedule;
  if (s.kind === "every" && (!s.every_min || s.every_min < 1)) return "Informe de quantos em quantos minutos.";
  if ((s.kind === "daily" || s.kind === "weekly") && !/^\d{1,2}:\d{2}$/.test(s.time ?? "")) return "Horário no formato HH:MM.";
  if (s.kind === "weekly" && !(s.days && s.days.length)) return "Escolha ao menos um dia da semana.";
  if (s.kind === "cron" && (s.cron ?? "").trim().split(/\s+/).length !== 5) return "O cron precisa de 5 campos (minuto hora dia mês dia-da-semana).";
  if (a.precheck.kind === "command" && !(a.precheck.command ?? "").trim()) return "Escreva o comando do precheck.";
  return null;
}
