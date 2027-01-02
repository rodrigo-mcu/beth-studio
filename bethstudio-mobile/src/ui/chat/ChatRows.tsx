import Ionicons from "@expo/vector-icons/Ionicons";
import { memo, useMemo, useState } from "react";
import { Alert, Pressable, Text, View } from "react-native";
import type { Item } from "@/chat/rows";
import { chatTexts } from "@/chat/texts";
import { extractUserImages, hideImageMarkdown } from "@/shared/chatImages";
import { actionsSummary, shortArg, toolKind, type ToolStatus } from "@/shared/chatView";
import { outLabel, type OutMsg } from "@/shared/outbox";
import { parseReply, plainQuote } from "@/shared/replyText";
import type { Palette } from "../phoneColors";
import { ListenButton } from "./Listen";
import { MarkdownView, useCopy } from "./MarkdownView";
import type { ChatStyles } from "./styles";

// As linhas da conversa (src/chat/rows.ts), com o visual de ChatBubbles.tsx e OutStatus.tsx da página.

export interface RowProps {
  item: Item;
  s: ChatStyles;
  c: Palette;
  k: number;
  cwd: string | undefined;
  onRetry: (id: string) => void;
  onEdit: (id: string) => void;
  onDismiss: (id: string) => void;
  onOpenPage: () => void;
}

const images = (n: number) => (n === 1 ? "1 imagem" : `${n} imagens`);

function CopyBtn({ text, label, s, c }: { text: string; label: string; s: ChatStyles; c: Palette }) {
  const [done, copy] = useCopy();
  return (
    <Pressable style={s.copy} onPress={() => copy(text)} accessibilityRole="button" accessibilityLabel={done ? chatTexts().copied : label}>
      <Ionicons name={done ? "checkmark" : "copy-outline"} size={17} color={c.muted} />
    </Pressable>
  );
}

/** Embaixo da resposta: o mesmo, com o nome escrito. */
function CopyAction({ text, s, c }: { text: string; s: ChatStyles; c: Palette }) {
  const [done, copy] = useCopy();
  const t = chatTexts();
  return (
    <Pressable style={s.action} hitSlop={6} onPress={() => copy(text)} accessibilityRole="button" accessibilityLabel={done ? t.copied : t.copyReply}>
      <Ionicons name={done ? "checkmark" : "copy-outline"} size={15} color={c.muted} />
      <Text style={s.actionText} accessibilityLiveRegion="polite">
        {done ? t.copied : t.copy}
      </Text>
    </Pressable>
  );
}

/** O texto da pessoa; o que saiu do Responder da página mostra a citação discreta. */
function UserText({ text, s }: { text: string; s: ChatStyles }) {
  const r = useMemo(() => parseReply(text), [text]);
  if (!r)
    return (
      <Text style={s.text} selectable>
        {text}
      </Text>
    );
  return (
    <>
      {r.parts.map((p, i) => (
        <View key={i} style={i > 0 && { marginTop: 10 }}>
          {p.quote ? (
            <Text style={s.quoted}>{plainQuote(p.quote)}</Text>
          ) : (
            i === 0 && <Text style={s.quoted}>{r.when ? `Resposta à mensagem das ${r.when}` : "Resposta à mensagem do agente"}</Text>
          )}
          <Text style={s.text} selectable>
            {p.text}
          </Text>
        </View>
      ))}
    </>
  );
}

function Actions({ item, s, c }: { item: Extract<Item, { type: "actions" }>; s: ChatStyles; c: Palette }) {
  const [open, setOpen] = useState(false);
  const sum = actionsSummary(item.blocks);
  const color: Record<ToolStatus, string> = { ok: c.ok, running: c.wait, err: c.rec, none: c.faint };
  const state: Record<ToolStatus, string> = { ok: "", running: ", executando", err: ", com erro", none: "" };
  return (
    <View style={s.rowFirst}>
      <Pressable style={s.chip} onPress={() => setOpen(!open)} accessibilityRole="button" accessibilityState={{ expanded: open }} accessibilityLabel={`${sum.text}${state[sum.status]}`}>
        <View style={[s.dot, { backgroundColor: color[sum.status] }]} />
        <Text style={s.chipText}>{sum.text}</Text>
        <Ionicons name={open ? "chevron-down" : "chevron-forward"} size={14} color={c.muted} />
      </Pressable>
      {open && (
        <View style={s.actList}>
          {item.blocks.map((b, i) => (
            <Text key={i} style={s.small} selectable>
              <Text style={{ fontWeight: "700" }}>{b.tool || "ferramenta"}</Text> {shortArg(toolKind(b.tool), b.brief)}
            </Text>
          ))}
        </View>
      )}
    </View>
  );
}

function Note({ item, s }: { item: Extract<Item, { type: "note" }>; s: ChatStyles }) {
  const [open, setOpen] = useState(false);
  return (
    <View style={s.rowFirst}>
      <Pressable style={s.noteBtn} onPress={() => setOpen(!open)} accessibilityRole="button" accessibilityState={{ expanded: open }}>
        <Text style={s.small}>{item.title}</Text>
      </Pressable>
      {open && (
        <Text style={s.noteRaw} selectable>
          {item.raw.length > 4000 ? `${item.raw.slice(0, 4000)}\n…` : item.raw}
        </Text>
      )}
    </View>
  );
}

function Link({ label, onPress, s }: { label: string; onPress: () => void; s: ChatStyles }) {
  return (
    <Pressable style={s.link} onPress={onPress} accessibilityRole="button">
      <Text style={s.linkLabel}>{label}</Text>
    </Pressable>
  );
}

/** Mensagem que ainda não está na conversa, com o estado do envio. */
function Out({ item, s, c, cwd, onRetry, onEdit, onDismiss, onOpenPage }: RowProps & { item: Extract<Item, { type: "out" }> }) {
  const m: OutMsg = item.m;
  const l = outLabel(m, { queued: item.queued, late: item.late, cwd });
  const full = [...m.images, m.body].join("\n");
  const n = extractUserImages(full).length;
  const text = hideImageMarkdown(full, () => true).trim();
  const discard = () =>
    Alert.alert("Descartar a mensagem", "O texto já está na caixa do agente no PC, sem o Enter. Apague-o lá (Abrir na página) antes de mandar outra mensagem.", [
      { text: "Cancelar", style: "cancel" },
      { text: "Descartar", style: "destructive", onPress: () => onDismiss(m.id) },
    ]);
  return (
    <View style={s.rowFirst}>
      <View style={[s.brow, s.browUser]}>
        <View style={[s.bubble, s.bubbleUser]}>
          {!!text && <UserText text={text} s={s} />}
          {n > 0 && <Text style={s.small}>{images(n)}</Text>}
        </View>
        {!!m.body && <CopyBtn text={m.body} label={chatTexts().copyMessage} s={s} c={c} />}
      </View>
      <Text style={[s.meta, s.metaUser, { marginTop: 3 }, l.err && s.noteErr]} accessibilityLiveRegion="polite">
        {l.text}
        {l.detail ? ` · ${l.detail}` : ""}
      </Text>
      {(m.state === "failed" || item.late) && (
        <View style={[s.acts, { alignSelf: "flex-end" }]}>
          {m.state === "failed" ? (
            <>
              <Link label="Tentar de novo" onPress={() => onRetry(m.id)} s={s} />
              {/* já colada no PC: editar aqui e mandar de novo colaria o texto duas vezes */}
              {m.pasted ? <Link label="Descartar" onPress={discard} s={s} /> : <Link label="Editar" onPress={() => onEdit(m.id)} s={s} />}
            </>
          ) : (
            <>
              <Link label="Abrir o terminal" onPress={onOpenPage} s={s} />
              <Link label="Dispensar" onPress={() => onDismiss(m.id)} s={s} />
            </>
          )}
        </View>
      )}
    </View>
  );
}

export const ChatRow = memo(function ChatRow(p: RowProps) {
  const { item, s, c, k } = p;
  switch (item.type) {
    case "day":
    case "center":
      return <Text style={[s.center, s.rowFirst]}>{item.text}</Text>;
    case "note":
      return <Note item={item} s={s} />;
    case "user":
      return (
        <View style={[s.rowFirst, s.brow, s.browUser]}>
          <View style={[s.bubble, s.bubbleUser]}>
            {(!!item.text || item.images === 0) && <UserText text={item.text} s={s} />}
            {item.images > 0 && <Text style={s.small}>{images(item.images)}</Text>}
          </View>
          {!!item.copy && <CopyBtn text={item.copy} label={chatTexts().copyMessage} s={s} c={c} />}
        </View>
      );
    case "text":
      return (
        <View style={[s.rowFirst, s.answer]}>
          <View style={[s.bubble, s.bubbleAgent]}>
            <MarkdownView text={item.text} s={s} k={k} />
          </View>
          <View style={s.actions}>
            <CopyAction text={item.text} s={s} c={c} />
            {!!item.listen && <ListenButton id={item.key} text={item.listen} s={s} c={c} />}
          </View>
        </View>
      );
    case "actions":
      return <Actions item={item} s={s} c={c} />;
    case "meta":
      return <Text style={[s.meta, s.row, item.side === "user" && s.metaUser]}>{item.text}</Text>;
    case "out":
      return <Out {...p} item={item} />;
    case "typing":
      return (
        <View style={[s.bubble, s.bubbleAgent, s.typing, s.rowFirst]} accessible accessibilityLabel="O agente está trabalhando">
          <View style={s.typingDot} />
          <View style={s.typingDot} />
          <View style={s.typingDot} />
        </View>
      );
  }
}, sameRow);

/** Cada leitura da conversa refaz os objetos das linhas: compara o que aparece. */
function sameRow(a: RowProps, b: RowProps): boolean {
  if (a.s !== b.s || a.c !== b.c || a.k !== b.k || a.cwd !== b.cwd || a.onOpenPage !== b.onOpenPage || a.onRetry !== b.onRetry || a.onEdit !== b.onEdit || a.onDismiss !== b.onDismiss) return false;
  const x = a.item;
  const y = b.item;
  if (x === y) return true;
  if (x.type !== y.type || x.key !== y.key) return false;
  const kx = Object.keys(x) as (keyof Item)[];
  return kx.every((f) => x[f] === y[f] || (f === ("blocks" as keyof Item) && sameBlocks(x, y)));
}

function sameBlocks(x: Item, y: Item): boolean {
  if (x.type !== "actions" || y.type !== "actions" || x.blocks.length !== y.blocks.length) return false;
  return x.blocks.every((b, i) => b === y.blocks[i]);
}
