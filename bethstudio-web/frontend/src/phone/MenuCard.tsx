import { useEffect, useState, useSyncExternalStore } from "react";
import { Check, ChevronDown, ChevronUp, Loader2, PencilLine, Undo2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { isWriteOption, MENU_REPLY_MS, menuHeading, menuKey, menuRows, optionCheck, type AgentMenu } from "@/lib/agentMenu";

interface Props {
  conn: Connection;
  paneId: number;
  menu: AgentMenu;
  /** tamanho do texto do campo (A−/A+) */
  fontSize?: number;
  /** opção de escrever a própria resposta: põe o cursor no campo de mensagem */
  onWrite?: () => void;
}

/**
 * Menu do agente na tela do PC (/mcp, /model, pergunta de seleção, pedido de permissão…)
 * como botões grandes. Tocar: o PC leva o cursor até a opção, confere na tela e manda
 * Enter (agent_menu.go). Voltar = Esc.
 *
 * Os botões travam enquanto o PC escolhe, mas nunca sem prazo: no iPhone a conexão cai sem aviso,
 * o toque se perde e a resposta não vem (2026-12-24: os botões ficavam mortos até a tela mudar).
 */
export function MenuCard({ conn, paneId, menu, fontSize, onWrite }: Props) {
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [showCtx, setShowCtx] = useState(false);
  const [writing, setWriting] = useState(false);
  const key = menuKey(menu);
  const online = useSyncExternalStore(conn.subscribe, () => conn.getSnapshot().socket === "open");

  // A tela mudou (cursor andou, submenu abriu): libera os botões.
  useEffect(() => {
    setBusy(null);
  }, [key]);
  useEffect(() => {
    setErr(null);
    setShowCtx(false);
    setWriting(false);
  }, [menu.title, menu.question]);

  // Sem resposta: libera os botões, diz o que houve e confere a conexão.
  useEffect(() => {
    if (!busy) return;
    if (!online) {
      setBusy(null);
      setErr("A conexão com o PC caiu durante a escolha. Quando ela voltar, confira as opções e toque de novo.");
      return;
    }
    const t = window.setTimeout(() => {
      setBusy(null);
      setErr("O PC não respondeu. Confira as opções e toque de novo.");
      conn.checkAlive();
    }, MENU_REPLY_MS);
    return () => window.clearTimeout(t);
  }, [busy, online, conn]);

  useEffect(
    () =>
      conn.onMenuPick(paneId, (r) => {
        setBusy(null);
        setErr(r.ok ? null : (r.error ?? "Não deu para escolher."));
      }),
    [conn, paneId],
  );

  const pick = (label: string) => {
    if (busy) return;
    setErr(null);
    setWriting(false);
    // pedido de permissão não reconhecido por completo: a escolha vai com o id dele
    if (!(menu.id ? conn.menuAnswer(paneId, "option", menu.id, label) : conn.menuPick(paneId, label))) {
      setErr("Sem conexão com o PC.");
      return;
    }
    setBusy(label);
    navigator.vibrate?.(10);
  };

  // Escrever a resposta: o foco tem de sair daqui, dentro do toque, para o iPhone abrir o teclado.
  const write = (label: string) => {
    if (busy) return;
    setErr(null);
    if (!conn.menuMove(paneId, label)) {
      setErr("Sem conexão com o PC.");
      return;
    }
    setWriting(true);
    onWrite?.();
  };

  const scroll = (down: boolean) => {
    if (busy) return;
    setErr(null);
    if (conn.menuScroll(paneId, down)) setBusy(down ? "↓" : "↑");
  };

  const back = () => {
    setErr(null);
    if (!(menu.id ? conn.menuAnswer(paneId, "deny", menu.id) : conn.send(paneId, "\x1b"))) setErr("Sem conexão com o PC.");
  };

  const head = menuHeading(menu);
  const ctx = menu.context ?? [];
  const style = fontSize ? { fontSize: `${Math.max(14, fontSize)}px` } : undefined;

  return (
    <section className={menu.kind === "permission" ? "p-amenu p-amenu--perm" : "p-amenu"} aria-label={head.title}>
      <div className="p-amenu__scroll">
        <header className="p-amenu__head">
          <div className={head.title.length > 140 ? "p-amenu__title p-amenu__title--long" : "p-amenu__title"}>{head.title}</div>
          {head.sub && <div className="p-amenu__sub">{head.sub}</div>}
          {ctx.length > 0 && (
            <button type="button" className="p-amenu__ctx" aria-expanded={showCtx} onClick={() => setShowCtx((s) => !s)}>
              {showCtx || ctx.length <= 2 ? ctx.join("\n") : `${ctx.slice(0, 2).join("\n")}\n…`}
            </button>
          )}
        </header>
        <div className="p-amenu__list" role="listbox" aria-label="Opções">
          {(menu.more_above ?? 0) > 0 && (
            <button type="button" className="p-amenu__more" disabled={!!busy} onClick={() => scroll(false)}>
              <ChevronUp size={16} /> mais {menu.more_above} acima
            </button>
          )}
          {menuRows(menu).map(({ group, option, index }) => {
            const own = isWriteOption(option);
            const { checked, label } = optionCheck(option);
            return (
              <div key={`${index}:${option.label}`} className="p-amenu__row">
                {group && <div className="p-amenu__group">{group}</div>}
                <button
                  type="button"
                  role="option"
                  aria-selected={index === menu.selected}
                  className={index === menu.selected ? "p-amenu__opt p-amenu__opt--cur" : "p-amenu__opt"}
                  style={style}
                  disabled={!!busy}
                  onClick={() => (own ? write(option.label) : pick(option.label))}
                >
                  {own ? (
                    <span className="p-amenu__num">
                      <PencilLine size={15} aria-hidden />
                    </span>
                  ) : checked !== undefined ? (
                    <span className={checked ? "p-amenu__box p-amenu__box--on" : "p-amenu__box"} role="img" aria-label={checked ? "Marcada" : "Desmarcada"}>
                      {checked && <Check size={16} strokeWidth={3} aria-hidden />}
                    </span>
                  ) : option.num ? (
                    <span className="p-amenu__num">{option.num}</span>
                  ) : null}
                  <span className="p-amenu__txt">
                    <span className="p-amenu__label">{own ? "Escrever outra resposta" : label}</span>
                    {option.detail && <span className="p-amenu__detail">{option.detail}</span>}
                  </span>
                  {busy === option.label && <Loader2 size={18} className="p-spin" />}
                </button>
              </div>
            );
          })}
          {(menu.more_below ?? 0) > 0 && (
            <button type="button" className="p-amenu__more" disabled={!!busy} onClick={() => scroll(true)}>
              <ChevronDown size={16} /> mais {menu.more_below} abaixo
            </button>
          )}
        </div>
      </div>
      {writing && !err && <p className="p-note">Escreva ou dite a resposta no campo abaixo e toque em Enviar.</p>}
      {err && (
        <p className="p-note p-note--err" role="alert">
          {err}
        </p>
      )}
      <div className="p-amenu__foot">
        <span className="p-amenu__hint">A opção marcada é a do cursor no PC.</span>
        <button type="button" className="p-btn p-btn--quiet p-amenu__back" onClick={back}>
          <Undo2 size={16} /> Voltar (Esc)
        </button>
      </div>
    </section>
  );
}
