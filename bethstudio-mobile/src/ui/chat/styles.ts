import { Platform, StyleSheet } from "react-native";
import { CHAT_BASE_PX } from "@/shared/phoneChatApi";
import type { Palette } from "../phoneColors";

// Medidas do phone.css (.pc-*, .p-amenu, .p-compose, .p-vstat...). k = tamanho do texto (A−/A+).

export const MONO = Platform.select({ ios: "Menlo", default: "monospace" });

/** color-mix(in srgb, a p%, b), para cores #rrggbb. */
export function mix(a: string, b: string, p: number): string {
  const x = parseInt(a.slice(1), 16);
  const y = parseInt(b.slice(1), 16);
  const ch = (s: number) => Math.round(((x >> s) & 255) * p + ((y >> s) & 255) * (1 - p));
  return `#${[16, 8, 0].map((s) => ch(s).toString(16).padStart(2, "0")).join("")}`;
}

export type ChatStyles = ReturnType<typeof chatStyles>;

export function chatStyles(c: Palette, k: number) {
  const px = CHAT_BASE_PX * k;
  return StyleSheet.create({
    root: { flex: 1, backgroundColor: c.bg },
    fill: { flex: 1, minHeight: 0 },
    top: { flexDirection: "row", alignItems: "center", gap: 4, minHeight: 56, paddingBottom: 6, paddingHorizontal: 4, borderBottomWidth: 1, borderColor: c.line, backgroundColor: c.bg },
    topMain: { flex: 1, minWidth: 0 },
    title: { color: c.ink, fontSize: 17, fontWeight: "700", letterSpacing: -0.2 },
    sub: { flexDirection: "row", alignItems: "center", gap: 6 },
    subText: { color: c.muted, fontSize: 13, flexShrink: 1 },
    dot: { width: 8, height: 8, borderRadius: 4 },
    iconBtn: { width: 44, height: 44, borderRadius: 22, alignItems: "center", justifyContent: "center" },
    badge: { position: "absolute", top: 4, right: 2, minWidth: 18, height: 18, borderRadius: 9, backgroundColor: c.brand, alignItems: "center", justifyContent: "center", paddingHorizontal: 4 },
    badgeText: { color: c.brandInk, fontSize: 11, fontWeight: "700" },
    banner: { paddingVertical: 8, paddingHorizontal: 16, gap: 4, backgroundColor: c.surface, borderBottomWidth: 1, borderColor: c.line },
    bannerBad: { backgroundColor: c.recSoft },
    bannerText: { color: c.muted, fontSize: 13 },
    band: { flexDirection: "row", alignItems: "center", gap: 8, paddingVertical: 8, paddingHorizontal: 12, backgroundColor: c.waitSoft, borderBottomWidth: 1, borderColor: c.line },
    bandText: { flex: 1, color: c.ink, fontSize: 14 },
    bandBtn: { minHeight: 36, paddingHorizontal: 14, borderRadius: 18, backgroundColor: c.brand, justifyContent: "center" },
    // conversa
    listContent: { flexGrow: 1, justifyContent: "flex-end", paddingTop: 18, paddingBottom: 12, paddingHorizontal: 10 },
    row: { marginTop: 3 },
    rowFirst: { marginTop: 10 },
    brow: { flexDirection: "row", alignItems: "flex-end", gap: 2, maxWidth: "94%" },
    browUser: { alignSelf: "flex-end", flexDirection: "row-reverse" },
    bubble: { flexShrink: 1, minWidth: 0, paddingVertical: 8, paddingHorizontal: 12, borderRadius: 16 },
    bubbleUser: { backgroundColor: mix(c.ink, c.surface, 0.13), borderBottomRightRadius: 5 },
    bubbleAgent: { backgroundColor: c.surface, borderWidth: 1, borderColor: c.line, borderBottomLeftRadius: 5 },
    text: { color: c.ink, fontSize: px, lineHeight: px * 1.5 },
    small: { color: c.muted, fontSize: 13 * k },
    quoted: { color: c.muted, fontSize: 13 * k, lineHeight: 18 * k, borderLeftWidth: 2, borderColor: c.line, paddingLeft: 8, marginBottom: 4 },
    meta: { color: c.muted, fontSize: 12 * k, paddingHorizontal: 6 },
    metaUser: { alignSelf: "flex-end", textAlign: "right" },
    copy: { width: 44, height: 44, borderRadius: 22, alignItems: "center", justifyContent: "center" },
    // resposta do agente: o balão e, embaixo, Copiar e Ouvir (32 + hitSlop 6 = 44 pt de toque)
    answer: { alignSelf: "flex-start", maxWidth: "94%" },
    actions: { flexDirection: "row", gap: 12, paddingTop: 4, paddingHorizontal: 4 },
    action: { flexDirection: "row", alignItems: "center", gap: 5, minHeight: 32, minWidth: 44, paddingHorizontal: 6 },
    actionText: { color: c.muted, fontSize: 13 },
    chip: { alignSelf: "flex-start", maxWidth: "94%", flexDirection: "row", alignItems: "center", gap: 8, minHeight: 36, paddingHorizontal: 12, borderRadius: 18, borderWidth: 1, borderColor: c.line, backgroundColor: c.bg },
    chipText: { color: c.muted, fontSize: 13.5 * k, flexShrink: 1 },
    actList: { paddingLeft: 18, paddingRight: 4, paddingTop: 4, gap: 2 },
    center: { alignSelf: "center", textAlign: "center", color: c.muted, fontSize: 12.5 },
    noteBtn: { minHeight: 32, justifyContent: "center" },
    noteRaw: { marginTop: 4, padding: 8, borderRadius: 8, backgroundColor: c.surface, color: c.muted, fontSize: 12 * k, fontFamily: MONO },
    older: { alignSelf: "center", minHeight: 40, minWidth: 180, paddingHorizontal: 16, borderRadius: 20, borderWidth: 1, borderColor: c.line, alignItems: "center", justifyContent: "center", marginBottom: 6 },
    typing: { alignSelf: "flex-start", flexDirection: "row", gap: 5, paddingVertical: 12, paddingHorizontal: 14 },
    typingDot: { width: 7, height: 7, borderRadius: 4, backgroundColor: c.muted },
    empty: { flex: 1, alignItems: "center", justifyContent: "center", gap: 10, padding: 28 },
    emptyText: { maxWidth: 420, textAlign: "center", color: c.muted, fontSize: 14.5, lineHeight: 21 },
    live: { position: "absolute", right: 14, bottom: 12, flexDirection: "row", alignItems: "center", gap: 6, height: 36, paddingHorizontal: 14, borderRadius: 18, backgroundColor: c.brand },
    // markdown
    h: { color: c.ink, fontWeight: "700" },
    code: { fontFamily: MONO, fontSize: px * 0.88, backgroundColor: c.surface2 },
    linkText: { color: c.brand, textDecorationLine: "underline" },
    item: { flexDirection: "row", gap: 6 },
    // não use flex: 1 aqui: ele zera a largura de partida, e um balão só com lista fica da largura da marca
    itemText: { flexGrow: 1, flexShrink: 1 },
    quote: { borderLeftWidth: 3, borderColor: c.line, paddingLeft: 10, gap: 6 },
    hr: { height: 1, backgroundColor: c.line, marginVertical: 4 },
    codeBox: { borderRadius: 8, overflow: "hidden", backgroundColor: c.termBg },
    codeBar: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", paddingHorizontal: 10, backgroundColor: c.surface2 },
    codeLang: { color: c.muted, fontSize: 12 },
    codeCopy: { minHeight: 36, paddingHorizontal: 8, justifyContent: "center" },
    // o ScrollView cresce por padrão (flexGrow: 1), e o Yoga dava ao balão com tabela ou código a altura da
    // conversa inteira: a tela ficava em branco e as mensagens mais novas saíam do alcance da rolagem
    wide: { flexGrow: 0 },
    codeBody: { paddingVertical: 10, paddingHorizontal: 12 },
    codeText: { color: c.termInk, fontFamily: MONO, fontSize: 13 * k, lineHeight: 13 * k * 1.4 },
    // rodapé
    dock: { flexShrink: 1, backgroundColor: c.surface, borderTopWidth: 1, borderColor: c.line },
    card: { flexShrink: 1, marginTop: 8, marginHorizontal: 10, paddingTop: 10, paddingHorizontal: 10, paddingBottom: 6, borderRadius: 14, borderWidth: 1, borderColor: c.wait, backgroundColor: c.surface2 },
    cardTitle: { color: c.ink, fontSize: 15, fontWeight: "700", paddingHorizontal: 4 },
    cardSub: { color: c.muted, fontSize: 13, marginTop: 2, paddingHorizontal: 4 },
    cardBody: { marginVertical: 8, paddingVertical: 6, paddingHorizontal: 8, borderRadius: 10, overflow: "hidden", backgroundColor: c.termBg, color: c.termInk, fontFamily: MONO, fontSize: 12, lineHeight: 17 },
    opt: { minHeight: 44, justifyContent: "center", paddingVertical: 8, paddingHorizontal: 12, borderRadius: 10, backgroundColor: c.surface, borderWidth: 1, borderColor: c.line, marginBottom: 6 },
    optText: { color: c.ink, fontSize: 15 },
    permRow: { flexDirection: "row", gap: 10, marginTop: 10, marginBottom: 4 },
    btn: { minHeight: 44, paddingHorizontal: 18, borderRadius: 22, alignItems: "center", justifyContent: "center" },
    btnText: { color: c.ink, fontSize: 15, fontWeight: "600" },
    grow: { flex: 1 },
    off: { opacity: 0.6 },
    review: { marginTop: 10, marginHorizontal: 12, paddingVertical: 10, paddingHorizontal: 12, borderRadius: 14, backgroundColor: c.surface2, gap: 4 },
    reviewText: { color: c.ink, fontSize: 14 },
    acts: { flexDirection: "row", flexWrap: "wrap", columnGap: 14 },
    link: { minHeight: 36, justifyContent: "center" },
    linkLabel: { color: c.brand, fontSize: 14, fontWeight: "600" },
    note: { marginTop: 10, marginHorizontal: 14, color: c.muted, fontSize: 14 },
    noteErr: { color: c.rec },
    vstat: { flexDirection: "row", alignItems: "center", flexWrap: "wrap", gap: 10, marginTop: 10, marginHorizontal: 12, paddingVertical: 10, paddingHorizontal: 12, borderRadius: 14, backgroundColor: c.surface2 },
    vstatText: { flex: 1, minWidth: 140, gap: 2 },
    vstatTitle: { color: c.ink, fontSize: 15, fontWeight: "600" },
    vstatDetail: { color: c.muted, fontSize: 13 },
    compose: { paddingTop: 8, paddingHorizontal: 8, gap: 6 },
    field: { minHeight: 44, borderWidth: 1, borderColor: c.line, borderRadius: 22, backgroundColor: c.bg, color: c.ink, paddingTop: 11, paddingBottom: 11, paddingHorizontal: 16, fontSize: Math.max(16, 16 * k), textAlignVertical: "top" },
    bar: { flexDirection: "row", alignItems: "center", gap: 6 },
    pasteSystem: { width: 44, height: 44 },
    readBar: { flexDirection: "row", alignItems: "center", gap: 4, marginTop: 8, marginHorizontal: 8, paddingHorizontal: 4, borderRadius: 24, backgroundColor: c.surface2 },
    readText: { flex: 1, color: c.ink, fontSize: 14, paddingHorizontal: 8, paddingVertical: 8 },
    thumbs: { flexDirection: "row", flexWrap: "wrap", gap: 8, paddingHorizontal: 4 },
    thumb: { width: 64, height: 64, borderRadius: 10, overflow: "hidden", backgroundColor: c.surface2, alignItems: "center", justifyContent: "center" },
    thumbImg: { position: "absolute", top: 0, left: 0, right: 0, bottom: 0 },
    thumbX: { position: "absolute", top: 0, right: 0, width: 44, height: 44, alignItems: "flex-end", padding: 2 },
    round: { width: 44, height: 44, borderRadius: 22, alignItems: "center", justifyContent: "center" },
    brand: { backgroundColor: c.brand },
    soft: { backgroundColor: c.surface2 },
    stop: { flexDirection: "row", gap: 8, height: 44, paddingHorizontal: 16, borderRadius: 22, backgroundColor: c.surface2, alignItems: "center", justifyContent: "center" },
    rec: { flexDirection: "row", alignItems: "center", gap: 8, paddingTop: 8, paddingHorizontal: 8 },
    recMeter: { flex: 1, height: 44, borderRadius: 22, backgroundColor: c.recSoft, flexDirection: "row", alignItems: "center", gap: 10, paddingHorizontal: 16, overflow: "hidden" },
    recTime: { color: c.rec, fontSize: 16, fontWeight: "700", fontVariant: ["tabular-nums"] },
    recTrack: { flex: 1, height: 6, borderRadius: 3, backgroundColor: c.surface2, overflow: "hidden" },
    recFill: { height: 6, backgroundColor: c.rec },
    // menu
    scrim: { position: "absolute", top: 0, left: 0, right: 0, bottom: 0, backgroundColor: "#00000055" },
    menu: { position: "absolute", right: 8, width: 300, backgroundColor: c.surface, borderRadius: 14, borderWidth: 1, borderColor: c.line, paddingVertical: 6, overflow: "hidden" },
    menuRow: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", gap: 12, minHeight: 48, paddingHorizontal: 16 },
    menuText: { color: c.ink, fontSize: 16, flexShrink: 1 },
    stepBtn: { minWidth: 44, height: 36, borderRadius: 10, backgroundColor: c.surface2, alignItems: "center", justifyContent: "center" },
  });
}
