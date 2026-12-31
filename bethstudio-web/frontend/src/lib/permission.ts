// Pedido de permissão do agente como cartão com Permitir e Negar, no chat do Studio e no do
// celular (agent_permission.go). O PC só responde ao pedido cujo id foi mostrado aqui, uma vez.
import { useCallback, useEffect, useRef, useState } from "react";
import type { Connection } from "./connection";
import { MENU_REPLY_MS, type AgentMenu, type AgentMenuOption } from "./agentMenu.ts";

/** Um cartão novo não aceita clique antes disto: o segundo toque de um clique duplo cai nele. */
export const PERM_ARM_MS = 600;
/** Quanto o motivo de uma resposta que não valeu fica na tela depois que o pedido some. */
export const PERM_NOTE_MS = 9000;
const AFTER_SENT_MS = 2500;

export type PermissionKind = "allow" | "deny" | "option";

export interface PermissionView {
  id: string;
  /** "Do you want to proceed?" */
  question: string;
  /** "Bash command" */
  tool: string;
  /** o que será permitido, como está na tela do agente */
  body: string;
  /** as outras opções, com o texto do agente ("Yes, and don't ask again…") */
  others: AgentMenuOption[];
  answered: boolean;
}

/** O cartão, ou null quando o pedido não foi reconhecido com segurança (só o aviso, sem botões). */
export function permissionView(menu: AgentMenu | null | undefined): PermissionView | null {
  const p = menu?.perm;
  if (!menu || menu.kind !== "permission" || !menu.id || !p?.safe || !p.body?.length || !menu.options[p.allow]) return null;
  return {
    id: menu.id,
    question: menu.question || menu.title,
    tool: p.tool || menu.title,
    body: p.body.join("\n"),
    others: menu.options.filter((_, i) => i !== p.allow && i !== p.deny),
    answered: !!menu.answered,
  };
}

export const optionText = (o: AgentMenuOption) => (o.detail ? `${o.label} ${o.detail}` : o.label);

export interface PermissionAnswer {
  /** botões desligados: cartão recém-chegado, resposta a caminho ou já dada */
  locked: boolean;
  sending: boolean;
  sent: boolean;
  /** por que a resposta não valeu; fica um tempo mesmo depois que o pedido some */
  note: string;
  /** a resposta acabou de sair: o aviso de espera ainda pode estar atrasado */
  justSent: boolean;
  answer: (kind: PermissionKind, label: string) => void;
}

interface State {
  id: string;
  phase: "new" | "ready" | "sending" | "sent" | "closed";
}

export function usePermissionAnswer(conn: Connection, pane: number, view: PermissionView | null): PermissionAnswer {
  const id = view?.id ?? "";
  const [st, setSt] = useState<State>({ id: "", phase: "new" });
  const [note, setNote] = useState("");
  const [justSent, setJustSent] = useState(false);
  // o último pedido respondido daqui; a trava vale na hora do clique, antes do próximo desenho
  const sentFor = useRef("");
  const cur = st.id === id ? st.phase : "new";

  useEffect(() => {
    if (!id) return;
    const t = window.setTimeout(() => setSt({ id, phase: "ready" }), PERM_ARM_MS);
    return () => window.clearTimeout(t);
  }, [id, pane]);

  useEffect(
    () =>
      conn.onMenuPick(pane, (r) => {
        if (!r.id || r.id !== sentFor.current) return; // resposta de outro pedido
        if (!r.ok && !r.done) sentFor.current = "";
        const phase = r.ok ? "sent" : r.done ? "closed" : "ready";
        setSt((s) => (s.id === r.id ? { id: s.id, phase } : s)); // já é outro pedido: só o motivo aparece
        setNote(r.ok ? "" : (r.error ?? "Não deu para responder."));
        setJustSent(r.ok);
      }),
    [conn, pane],
  );

  useEffect(() => {
    if (cur !== "sending") return;
    const t = window.setTimeout(() => {
      // repetir é seguro: o PC aceita uma resposta só por pedido
      sentFor.current = "";
      setSt({ id, phase: "ready" });
      setNote("O PC não respondeu. Confira o pedido e tente de novo.");
      conn.checkAlive();
    }, MENU_REPLY_MS);
    return () => window.clearTimeout(t);
  }, [cur, id, conn]);

  useEffect(() => {
    if (!note || id) return;
    const t = window.setTimeout(() => setNote(""), PERM_NOTE_MS);
    return () => window.clearTimeout(t);
  }, [note, id]);
  useEffect(() => {
    if (!justSent) return;
    const t = window.setTimeout(() => setJustSent(false), AFTER_SENT_MS);
    return () => window.clearTimeout(t);
  }, [justSent]);
  useEffect(() => {
    setNote("");
    setJustSent(false);
  }, [pane]);

  const locked = cur !== "ready" || !!view?.answered;
  const answer = useCallback(
    (kind: PermissionKind, label: string) => {
      if (!id || locked || sentFor.current === id) return;
      if (!conn.menuAnswer(pane, kind, id, label)) {
        setNote("Sem conexão com o PC. Nada foi respondido.");
        return;
      }
      sentFor.current = id;
      setNote("");
      setSt({ id, phase: "sending" });
    },
    [conn, pane, id, locked],
  );

  return { locked, sending: cur === "sending", sent: cur === "sent" || !!view?.answered, note, justSent, answer };
}

const MENU_POLL_MS = 700;

/** Studio do PC: o menu na tela do terminal, enquanto o agente espera (`on`); undefined = lendo. O celular recebe por evento. */
export function usePaneMenu(conn: Connection, pane: number, on: boolean): AgentMenu | null | undefined {
  const [got, setGot] = useState<{ pane: number; menu: AgentMenu | null | undefined }>({ pane, menu: undefined });
  useEffect(() => {
    if (!on) {
      setGot({ pane, menu: undefined });
      return;
    }
    let stop = false;
    let timer = 0;
    const tick = async () => {
      let menu: AgentMenu | null = null;
      try {
        if (document.visibilityState !== "hidden") menu = (await conn.api<{ menu: AgentMenu | null }>("/api/chat/menu", { pane })).menu ?? null;
      } catch {
        /* Studio remoto ou sem conexão: fica o aviso com o atalho para o terminal */
      }
      if (stop) return;
      setGot((old) => (old.pane === pane && JSON.stringify(old.menu) === JSON.stringify(menu) ? old : { pane, menu }));
      timer = window.setTimeout(() => void tick(), MENU_POLL_MS);
    };
    void tick();
    return () => {
      stop = true;
      window.clearTimeout(timer);
    };
  }, [conn, pane, on]);
  if (!on) return null;
  return got.pane === pane ? got.menu : undefined;
}
