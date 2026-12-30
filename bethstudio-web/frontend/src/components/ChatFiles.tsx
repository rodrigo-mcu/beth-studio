import { createContext, useContext, useState } from "react";
import { ChevronRight, GitCompareArrows, Loader2 } from "lucide-react";
import { baseName } from "@/lib/chatFluid";
import { diffReason, dirLabel, recordedEdits, type FileChange } from "@/lib/chatFiles";
import { CleanCtx } from "./ChatClean";
import { useKept } from "./ChatKeep";
import { FileKindIcon } from "./FileKindIcon";

// Arquivos alterados no fim do turno (estilo Fluido). O clique abre o arquivo no painel Mudanças; quando o git
// não tem o que mostrar (já no commit, fora do repositório), a edição gravada na conversa abre aqui mesmo.

export interface FilesEnv {
  /** pasta do terminal, para encurtar os caminhos */
  folder: string;
  /** o caminho como este PC abre (WSL vira \\wsl.localhost\...); null = não dá para saber */
  resolve: (path: string) => string | null;
  /** null = abriu no painel; texto = por que não abriu */
  open: (path: string) => Promise<string | null>;
  /** algo vai abrir na lista: quem clicou vai ler, a janela não puxa para o fim */
  revealed: () => void;
}
export const FilesCtx = createContext<FilesEnv | null>(null);

const SHOWN = 5;

// Por que cada edição está aberta: sobrevive à troca de aba e a mensagens antigas que entram, como as outras escolhas.
const openWhy = new Map<string, string>();

/** `ids`: as mensagens do trecho, para lembrar o que foi aberto. */
export function ChangedFiles({ ids, files, partial }: { ids: string[]; files: FileChange[]; partial: boolean }) {
  const env = useContext(FilesCtx);
  const [all, setAll] = useKept("files", ids);
  const cut = !all && files.length > SHOWN + 1; // esconder um só não economiza nada
  const list = cut ? files.slice(0, SHOWN) : files;
  return (
    <section className="bc-files" aria-label="Arquivos alterados">
      <h4 className="bc-files-head">{files.length === 1 ? "1 arquivo alterado" : `${files.length} arquivos alterados`}</h4>
      <ul>
        {list.map((f) => (
          <FileRow key={f.path} f={f} id={`${ids[ids.length - 1]}:${f.path}`} />
        ))}
      </ul>
      {cut && (
        <button
          type="button"
          className="bc-files-more"
          onClick={() => {
            env?.revealed();
            setAll(true);
          }}
        >
          mais {files.length - SHOWN}
        </button>
      )}
      {partial && <p className="bc-files-note">O começo deste trabalho não está carregado: pode haver mais arquivos.</p>}
    </section>
  );
}

function FileRow({ f, id }: { f: FileChange; id: string }) {
  const env = useContext(FilesCtx);
  const clean = useContext(CleanCtx) !== null;
  const [why, setWhyState] = useState<string | null>(() => openWhy.get(id) ?? null); // aberto aqui, com o motivo
  const setWhy = (v: string | null) => {
    if (v === null) openWhy.delete(id);
    else openWhy.set(id, v);
    setWhyState(v);
  };
  const [busy, setBusy] = useState(false);
  const full = env?.resolve(f.path) ?? null;
  const name = baseName(f.path);
  const dir = dirLabel(full ?? f.path, env?.folder ?? "");

  const click = async () => {
    if (why !== null) {
      setWhy(null);
      return;
    }
    if (busy) return;
    let reason = "O painel Mudanças não está disponível para este caminho.";
    if (env && full) {
      setBusy(true);
      try {
        const r = await env.open(full);
        if (r === null) return;
        reason = r;
      } catch (e) {
        reason = diffReason((e as Error).message || "sem resposta do Studio");
      } finally {
        setBusy(false);
      }
    }
    env?.revealed();
    setWhy(reason);
  };

  return (
    <li>
      <button type="button" className="bc-file" aria-expanded={why !== null} aria-busy={busy || undefined} title={`${f.path}\nAbrir em Mudanças`} onClick={() => void click()}>
        <FileKindIcon name={name} size={16} />
        <span className="bc-file-name">{name}</span>
        <span className="bc-file-dir">{dir}</span>
        {f.add !== null && f.del !== null && (
          <span className="bc-file-stat" aria-label={`${f.add} linhas postas, ${f.del} tiradas`}>
            <span className="bc-add">+{f.add}</span> {!(clean && f.del === 0) && <span className="bc-del">−{f.del}</span>}
          </span>
        )}
        {busy ? <Loader2 size={13} className="bc-file-go animate-spin" aria-hidden /> : why !== null ? <ChevronRight size={13} className="bc-file-go bc-chev bc-chev-open" aria-hidden /> : <GitCompareArrows size={13} className="bc-file-go" aria-hidden />}
      </button>
      {why !== null && <Recorded f={f} why={why} />}
    </li>
  );
}

function Recorded({ f, why }: { f: FileChange; why: string }) {
  const { parts, missing } = recordedEdits(f.edits);
  return (
    <div className="bc-rec">
      <p role="status">
        {why} {parts.length > 0 && "Esta é a edição feita neste turno:"}
      </p>
      {parts.length > 0 && (
        <div className="bc-rec-code" tabIndex={0} role="group" aria-label={`Edição de ${baseName(f.path)}`}>
          {parts.map((p, i) => (
            <div key={i} className="bc-rec-part">
              {p.map((l, j) => (
                <div key={j} className="bc-rec-line" data-kind={l.kind}>
                  <span aria-hidden>{l.kind === "add" ? "+" : l.kind === "del" ? "−" : " "}</span>
                  {l.text || " "}
                </div>
              ))}
            </div>
          ))}
        </div>
      )}
      {missing > 0 && <p>{missing === f.edits.length ? "A edição é longa demais para mostrar aqui; ela está no terminal." : `${missing === 1 ? "Mais 1 edição longa" : `Mais ${missing} edições longas`} deste arquivo só no terminal.`}</p>}
    </div>
  );
}
