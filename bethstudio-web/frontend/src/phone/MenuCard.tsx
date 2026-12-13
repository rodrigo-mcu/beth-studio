import { useEffect, useState } from "react";
import { ChevronDown, ChevronUp, Loader2, Undo2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { menuHeading, menuKey, menuRows, type AgentMenu } from "@/lib/agentMenu";

interface Props {
  conn: Connection;
  paneId: number;
  menu: AgentMenu;
  /** tamanho do texto do campo (A−/A+) */
  fontSize?: number;
}

/**
 * Menu do agente na tela do PC (/mcp, /model, pergunta de seleção, pedido de permissão…)
 * como botões grandes. Tocar: o PC leva o cursor até a opção, confere na tela e manda
 * Enter (agent_menu.go). Voltar = Esc.
 */
export function MenuCard({ conn, paneId, menu, fontSize }: Props) {
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [showCtx, setShowCtx] = useState(false);
  const key = menuKey(menu);

  // A tela mudou (cursor andou, submenu abriu): libera os botões.
  useEffect(() => {
    setBusy(null);
  }, [key]);
  useEffect(() => {
    setErr(null);
    setShowCtx(false);
  }, [menu.title, menu.question]);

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
    if (!conn.menuPick(paneId, label)) {
      setErr("Sem conexão com o PC.");
      return;
    }
    setBusy(label);
    navigator.vibrate?.(10);
  };

  const scroll = (down: boolean) => {
    if (busy) return;
    setErr(null);
    if (conn.menuScroll(paneId, down)) setBusy(down ? "↓" : "↑");
  };

  const back = () => {
    setErr(null);
    if (!conn.send(paneId, "\x1b")) setErr("Sem conexão com o PC.");
  };

  const head = menuHeading(menu);
  const ctx = menu.context ?? [];
  const style = fontSize ? { fontSize: `${Math.max(14, fontSize)}px` } : undefined;

  return (
    <section className={menu.kind === "permission" ? "p-amenu p-amenu--perm" : "p-amenu"} aria-label={head.title}>
      <header className="p-amenu__head">
        <div className="p-amenu__title">{head.title}</div>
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
        {menuRows(menu).map(({ group, option, index }) => (
          <div key={`${index}:${option.label}`} className="p-amenu__row">
            {group && <div className="p-amenu__group">{group}</div>}
            <button
              type="button"
              role="option"
              aria-selected={index === menu.selected}
              className={index === menu.selected ? "p-amenu__opt p-amenu__opt--cur" : "p-amenu__opt"}
              style={style}
              disabled={!!busy}
              onClick={() => pick(option.label)}
            >
              {option.num ? <span className="p-amenu__num">{option.num}</span> : null}
              <span className="p-amenu__txt">
                <span className="p-amenu__label">{option.label}</span>
                {option.detail && <span className="p-amenu__detail">{option.detail}</span>}
              </span>
              {busy === option.label && <Loader2 size={18} className="p-spin" />}
            </button>
          </div>
        ))}
        {(menu.more_below ?? 0) > 0 && (
          <button type="button" className="p-amenu__more" disabled={!!busy} onClick={() => scroll(true)}>
            <ChevronDown size={16} /> mais {menu.more_below} abaixo
          </button>
        )}
      </div>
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
