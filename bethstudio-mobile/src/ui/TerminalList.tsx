import Ionicons from "@expo/vector-icons/Ionicons";
import { addNetworkStateListener } from "expo-network";
import { router } from "expo-router";
import { StatusBar } from "expo-status-bar";
import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore, type ComponentProps } from "react";
import { Alert, AppState, Image, Modal, Pressable, RefreshControl, ScrollView, SectionList, StyleSheet, Text, TextInput, useColorScheme, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { ListClient } from "@/phone/listClient";
import { nativeSession } from "@/phone/nativeSession";
import { nativeSocket } from "@/phone/nativeSocket";
import { prefs, SCALE_MAX, SCALE_MIN, SCALE_STEP } from "@/phone/prefs";
import { buildView, lastSeenText, terminalRoute, type Row } from "@/phone/rows";
import { EXTRA_THEMES } from "@/shared/phoneThemes";
import { KIND_LABELS, touchRecent, type KindFilter } from "@/shared/phoneText";
import { loadPassword, loadSession } from "@/storage/secrets";
import { nativeHttp } from "@/voice/http";
import type { Take } from "@/voice/queue";
import { voice } from "@/voice/service";
import { paletteFor, THEME_OPTIONS, type Palette } from "./phoneColors";
import { TakesPanel } from "./TakesPanel";

// Lista de terminais e agentes em tela nativa (fase 1 da migração para telas
// nativas, docs/specs/2026-12-13-app-celular-nativo-design.md).
// Mesmo visual e mesmas regras da lista da página do celular
// (bethstudio-web/frontend/src/phone/AgentList.tsx): agentes esperando no
// topo, busca, tipos, tema e tamanho do texto. Tocar num terminal abre a tela
// atual dele (a página, em WebView) em /terminal/<id>; "Abrir agente" e a
// grade também abrem a página, já na tela certa.
//
// A fila de voz (áudios e textos) é ligada aqui: a lista fica montada por
// baixo da tela do terminal, então a fila continua andando nas duas.

const MARK = require("../../assets/icon.png") as number;

/** Toques seguidos no mesmo instante não abrem duas telas. */
const OPEN_GUARD_MS = 700;

interface Props {
  host: string;
  onChangeServer: () => void;
  onSubscription?: () => void;
}

export function TerminalList({ host, onChangeServer, onSubscription }: Props) {
  const insets = useSafeAreaInsets();
  const scheme = useColorScheme();
  const p = useSyncExternalStore(prefs.subscribe, prefs.get);
  useEffect(() => {
    void prefs.load();
  }, []);
  const c = paletteFor(p.theme, scheme);
  const k = p.scale / 100;
  const s = useMemo(() => makeStyles(c, k), [c, k]);

  // --- conexão com o PC (só a lista; as telas são da página)
  const client = useMemo(
    () =>
      new ListClient({
        host,
        http: nativeHttp,
        socket: nativeSocket,
        session: nativeSession(host),
      }),
    [host],
  );
  useEffect(() => {
    client.start();
    return () => client.stop();
  }, [client]);
  const snap = useSyncExternalStore(client.subscribe, client.getSnapshot);

  // voltou ao app / voltou a rede: confere a conexão e a fila de voz já
  useEffect(() => {
    let active = AppState.currentState === "active";
    const sub = AppState.addEventListener("change", (st) => {
      const was = active;
      active = st === "active";
      if (active && !was) {
        client.wake();
        voice.wake();
      }
    });
    const net = addNetworkStateListener((e) => {
      if (e.isConnected !== false && e.isInternetReachable !== false && active) client.wake();
    });
    return () => {
      sub.remove();
      net.remove();
    };
  }, [client]);

  // --- fila de voz
  useEffect(() => {
    void voice.init(host, loadPassword, loadSession);
    return () => voice.shutdown();
  }, [host]);
  const vs = useSyncExternalStore(voice.subscribe, voice.getSnapshot);
  const waitingTakes = vs.takes.filter((t) => t.status !== "recording" || t.parts.length > 0);
  const failedTakes = waitingTakes.filter((t) => t.status === "failed").length;
  const [panel, setPanel] = useState(false);

  // --- lista
  const [query, setQuery] = useState("");
  const [kind, setKind] = useState<KindFilter>("all");
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), panel ? 250 : 30_000);
    return () => clearInterval(t);
  }, [panel]);
  const view = useMemo(
    () => buildView({ panes: snap.panes, agents: snap.agents, names: snap.names, recent: p.recent, query, kind, now }),
    [snap.panes, snap.agents, snap.names, p.recent, query, kind, now],
  );
  const online = snap.conn === "open";

  const lastOpen = useRef(0);
  const open = useCallback(
    (href: string, id?: number) => {
      const t = Date.now();
      if (t - lastOpen.current < OPEN_GUARD_MS) return;
      lastOpen.current = t;
      if (id != null) {
        const alive = snap.panes ? new Set(snap.panes.map((x) => x.pane_id)) : undefined;
        prefs.setRecent(touchRecent(prefs.get().recent, id, t, alive));
      }
      router.push(href);
    },
    [snap.panes],
  );

  const [menu, setMenu] = useState(false);
  const changeServer = () => {
    Alert.alert("Trocar servidor ou senha", `Este celular sai de ${host} e volta para a tela de conectar (QR code ou domínio e senha). Os áudios na lista continuam guardados.`, [
      { text: "Cancelar", style: "cancel" },
      { text: "Trocar", style: "destructive", onPress: onChangeServer },
    ]);
  };
  const placeFromList = (_t: Take) => {
    setPanel(false);
    Alert.alert("Abra um terminal", "Abra o terminal que vai receber o texto: ele entra no campo de mensagem sozinho.");
  };

  const renderRow = ({ item }: { item: Row }) => (
    <Pressable
      onPress={() => open(terminalRoute(item.id, snap.panes, p.nativeChat), item.id)}
      style={({ pressed }) => [s.item, item.waiting && s.itemWait, pressed && { backgroundColor: c.surface }]}
      accessibilityRole="button"
      accessibilityLabel={`${item.name}, ${item.meta}${item.when ? `, esperando você ${item.when}` : ""}`}
    >
      <View style={s.itemBody}>
        <Text style={s.itemName} numberOfLines={1}>
          {item.agent && <Text style={[s.chip, { backgroundColor: item.agent.color }]}>{` ${item.agent.label} `}</Text>}
          {item.agent ? " " : ""}
          {item.name}
        </Text>
        <Text style={s.itemMeta} numberOfLines={1}>
          {item.meta}
        </Text>
      </View>
      {item.when && <Text style={s.itemWhen}>{item.when}</Text>}
    </Pressable>
  );

  const empty = () => {
    if (view.total === null) {
      if (snap.conn === "auth") return null;
      return (
        <View style={s.empty}>
          <Text style={s.emptyTitle}>{snap.conn === "offline" ? "O computador está desconectado" : "Buscando os terminais"}</Text>
          <Text style={s.emptyText}>
            {snap.conn === "offline" ? "O Beth Studio no PC não está ligado ao servidor agora. Confira se o PC está ligado e com internet." : "Se demorar, o Beth Studio no PC pode estar fechado."}
          </Text>
          {snap.conn === "offline" && lastSeenText(snap.lastSeen) && <Text style={s.emptyText}>{lastSeenText(snap.lastSeen)}</Text>}
        </View>
      );
    }
    if (view.filtering) {
      return (
        <View style={s.empty}>
          <Text style={s.emptyTitle}>Nenhum terminal com esse filtro</Text>
          <Pressable
            onPress={() => {
              setQuery("");
              setKind("all");
            }}
            accessibilityRole="button"
          >
            <Text style={s.link}>Mostrar todos</Text>
          </Pressable>
        </View>
      );
    }
    return (
      <View style={s.empty}>
        <Text style={s.emptyTitle}>Nenhum terminal aberto</Text>
        <Text style={s.emptyText}>Abra um terminal no Beth Studio do PC e ele aparece aqui.</Text>
      </View>
    );
  };

  return (
    <View style={[s.root, { paddingLeft: insets.left, paddingRight: insets.right }]}>
      <StatusBar style={c.dark ? "light" : "dark"} />
      <View style={[s.top, { paddingTop: insets.top + 6 }]}>
        <Image source={MARK} style={s.mark} accessibilityIgnoresInvertColors />
        <View style={s.topMain}>
          <Text style={s.title} numberOfLines={1}>
            Beth Studio
          </Text>
          <View style={s.sub}>
            <View style={[s.dot, online && { backgroundColor: c.ok }]} />
            <Text style={s.subText} numberOfLines={1}>
              {online ? "Conectado ao PC" : "Sem conexão com o PC"}
            </Text>
          </View>
        </View>
        <IconBtn icon="grid-outline" label="Ver todos os terminais em grade" color={c.muted} onPress={() => open("/terminal/grade")} />
        <IconBtn icon="add" size={26} label="Abrir agente" color={c.muted} disabled={!online} onPress={() => open("/terminal/novo")} />
        <Pressable
          style={({ pressed }) => [s.iconBtn, pressed && { backgroundColor: c.surface }]}
          onPress={() => setMenu(true)}
          accessibilityRole="button"
          accessibilityLabel={waitingTakes.length ? `Mais opções, ${waitingTakes.length} áudios ou textos na lista` : "Mais opções"}
        >
          <Ionicons name="ellipsis-vertical" size={20} color={c.muted} />
          {waitingTakes.length > 0 && (
            <View style={[s.badge, failedTakes > 0 && { backgroundColor: c.rec }]}>
              <Text style={s.badgeText}>{waitingTakes.length > 9 ? "9+" : waitingTakes.length}</Text>
            </View>
          )}
        </Pressable>
      </View>

      {snap.conn === "connecting" && view.total !== null && <Text style={s.banner}>Conectando ao PC…</Text>}
      {snap.conn === "offline" && view.total !== null && <Text style={[s.banner, s.bannerBad]}>O PC está desconectado do servidor. Tentando de novo…</Text>}
      {snap.conn === "auth" && (
        <View style={[s.bannerBox, s.bannerBad]}>
          <Text style={[s.bannerText, { color: c.ink }]}>{snap.message}</Text>
          <Pressable onPress={changeServer} accessibilityRole="button">
            <Text style={s.link}>Trocar servidor ou senha</Text>
          </Pressable>
        </View>
      )}

      {view.total !== null && view.total > 0 && (
        <View style={s.find}>
          <View style={s.search}>
            <Ionicons name="search" size={18} color={c.muted} />
            <TextInput
              style={s.searchInput}
              value={query}
              onChangeText={setQuery}
              placeholder="Procurar terminal"
              placeholderTextColor={c.faint}
              accessibilityLabel="Procurar terminal"
              autoCapitalize="none"
              autoCorrect={false}
              returnKeyType="search"
              clearButtonMode="never"
              keyboardAppearance={c.dark ? "dark" : "light"}
            />
            {query !== "" && (
              <Pressable onPress={() => setQuery("")} accessibilityRole="button" accessibilityLabel="Limpar a busca" hitSlop={8} style={s.clear}>
                <Ionicons name="close" size={18} color={c.muted} />
              </Pressable>
            )}
          </View>
          {view.chips.length > 2 && (
            <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={s.chips} keyboardShouldPersistTaps="handled">
              {view.chips.map((kc) => {
                const on = view.kind === kc;
                return (
                  <Pressable key={kc} onPress={() => setKind(kc)} style={[s.kindChip, on && { backgroundColor: c.ink, borderColor: c.ink }]} accessibilityRole="button" accessibilityState={{ selected: on }}>
                    <Text style={[s.kindChipText, on && { color: c.bg }]}>{kc === "all" ? "Todos" : KIND_LABELS[kc]}</Text>
                  </Pressable>
                );
              })}
            </ScrollView>
          )}
        </View>
      )}

      {p.iaChat && (
        <Pressable style={({ pressed }) => [s.item, { minHeight: 52 * k, borderBottomWidth: 1, borderColor: c.line }, pressed && { backgroundColor: c.surface }]} onPress={() => open("/ia")} accessibilityRole="button">
          <Ionicons name="chatbubbles-outline" size={20} color={c.muted} />
          <Text style={[s.itemName, { flex: 1 }]}>Conversar com IA</Text>
          <Ionicons name="chevron-forward" size={18} color={c.faint} />
        </Pressable>
      )}

      <SectionList
        style={s.list}
        sections={view.sections}
        keyExtractor={(r) => String(r.id)}
        renderItem={renderRow}
        renderSectionHeader={({ section }) => (section.title ? <Text style={[s.group, section.key === "wait" && { color: c.wait }]}>{section.title}</Text> : null)}
        ItemSeparatorComponent={() => <View style={s.sep} />}
        stickySectionHeadersEnabled={false}
        ListEmptyComponent={empty}
        keyboardShouldPersistTaps="handled"
        keyboardDismissMode="on-drag"
        contentContainerStyle={{ paddingBottom: insets.bottom + 12 }}
        initialNumToRender={20}
        windowSize={11}
        refreshControl={<RefreshControl refreshing={snap.refreshing} onRefresh={() => client.refresh()} tintColor={c.muted} colors={[c.brand]} progressBackgroundColor={c.surface} />}
      />

      <Modal visible={menu} transparent animationType="fade" onRequestClose={() => setMenu(false)}>
        <Pressable style={s.scrim} onPress={() => setMenu(false)} accessibilityLabel="Fechar o menu" />
        <View style={[s.menu, { top: insets.top + 52 }]} accessibilityViewIsModal>
          <ScrollView>
            <MenuItem
              s={s}
              label="Painel"
              icon="speedometer-outline"
              color={c.muted}
              onPress={() => {
                setMenu(false);
                open("/terminal/painel");
              }}
            />
            <MenuItem
              s={s}
              label={`Áudios e textos${waitingTakes.length ? ` (${waitingTakes.length}${failedTakes ? `, ${failedTakes} com falha` : ""})` : ""}`}
              icon="pulse"
              color={c.muted}
              onPress={() => {
                setMenu(false);
                setPanel(true);
              }}
            />
            <MenuItem
              s={s}
              label="Atualizar a lista"
              icon="refresh"
              color={c.muted}
              onPress={() => {
                setMenu(false);
                client.refresh();
              }}
            />
            <View style={s.menuRow}>
              <Text style={s.menuText}>Tamanho do texto</Text>
              <View style={s.stepper}>
                <Pressable style={[s.stepBtn, p.scale <= SCALE_MIN && s.off]} disabled={p.scale <= SCALE_MIN} onPress={() => prefs.setScale(p.scale - SCALE_STEP)} accessibilityRole="button" accessibilityLabel="Diminuir">
                  <Text style={s.menuText}>A−</Text>
                </Pressable>
                <Pressable style={[s.stepBtn, p.scale >= SCALE_MAX && s.off]} disabled={p.scale >= SCALE_MAX} onPress={() => prefs.setScale(p.scale + SCALE_STEP)} accessibilityRole="button" accessibilityLabel="Aumentar">
                  <Text style={s.menuText}>A+</Text>
                </Pressable>
              </View>
            </View>
            {p.scale !== 100 && <MenuItem s={s} label={`Voltar ao tamanho normal (${p.scale}%)`} onPress={() => prefs.setScale(100)} />}
            <Pressable style={({ pressed }) => [s.menuRow, pressed && s.menuPressed]} onPress={() => prefs.setNativeChat(!p.nativeChat)} accessibilityRole="switch" accessibilityLabel="Chat nativo (teste)" accessibilityState={{ checked: p.nativeChat }}>
              <Text style={s.menuText}>Chat nativo (teste)</Text>
              <Ionicons name={p.nativeChat ? "checkbox" : "square-outline"} size={22} color={p.nativeChat ? c.brand : c.muted} />
            </Pressable>
            <Pressable style={({ pressed }) => [s.menuRow, pressed && s.menuPressed]} onPress={() => prefs.setIaChat(!p.iaChat)} accessibilityRole="switch" accessibilityLabel="Conversa com IA (teste)" accessibilityState={{ checked: p.iaChat }}>
              <Text style={s.menuText}>Conversa com IA (teste)</Text>
              <Ionicons name={p.iaChat ? "checkbox" : "square-outline"} size={22} color={p.iaChat ? c.brand : c.muted} />
            </Pressable>
            <Text style={s.menuHint}>Tema</Text>
            <View style={s.seg} accessibilityRole="radiogroup" accessibilityLabel="Tema">
              {THEME_OPTIONS.map((o) => {
                const on = p.theme === o.id;
                return (
                  <Pressable key={o.id} style={[s.segBtn, on && { backgroundColor: c.brand }]} onPress={() => prefs.setTheme(o.id)} accessibilityRole="radio" accessibilityState={{ selected: on }}>
                    <Text style={[s.segText, on && { color: c.brandInk }]}>{o.label}</Text>
                  </Pressable>
                );
              })}
            </View>
            <View style={s.themes} accessibilityLabel="Mais temas">
              {EXTRA_THEMES.map((o) => {
                const on = p.theme === o.id;
                return (
                  <Pressable key={o.id} style={[s.themeBtn, on && { borderColor: c.brand }]} onPress={() => prefs.setTheme(o.id)} accessibilityRole="radio" accessibilityState={{ selected: on }}>
                    <View style={[s.swatch, { backgroundColor: o.colors.bg, borderColor: o.colors.line }]}>
                      <View style={[s.swatchDot, { backgroundColor: o.colors.brand }]} />
                    </View>
                    <Text style={s.themeText} numberOfLines={1}>
                      {o.label}
                    </Text>
                  </Pressable>
                );
              })}
            </View>
            <MenuItem
              s={s}
              label="Trocar servidor ou senha"
              icon="swap-horizontal-outline"
              color={c.muted}
              onPress={() => {
                setMenu(false);
                changeServer();
              }}
            />
          </ScrollView>
        </View>
      </Modal>

      <TakesPanel visible={panel} takes={waitingTakes} now={now} host={host} onClose={() => setPanel(false)} onPlace={placeFromList} onChangeServer={onChangeServer} onSubscription={onSubscription} />
    </View>
  );
}

function IconBtn({ icon, label, onPress, color, disabled, size = 22 }: { icon: IconName; label: string; onPress: () => void; color: string; disabled?: boolean; size?: number }) {
  return (
    <Pressable
      onPress={onPress}
      disabled={disabled}
      style={({ pressed }) => [base.iconBtn, { opacity: disabled ? 0.4 : pressed ? 0.6 : 1 }]}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityState={{ disabled: !!disabled }}
    >
      <Ionicons name={icon} size={size} color={color} />
    </Pressable>
  );
}

function MenuItem({ s, label, icon, color, onPress }: { s: Styles; label: string; icon?: IconName; color?: string; onPress: () => void }) {
  return (
    <Pressable style={({ pressed }) => [s.menuRow, pressed && s.menuPressed]} onPress={onPress} accessibilityRole="button" accessibilityLabel={label}>
      <Text style={s.menuText}>{label}</Text>
      {icon && <Ionicons name={icon} size={18} color={color} />}
    </Pressable>
  );
}

type IconName = ComponentProps<typeof Ionicons>["name"];

const base = StyleSheet.create({
  iconBtn: { width: 44, height: 44, borderRadius: 22, alignItems: "center", justifyContent: "center" },
});

type Styles = ReturnType<typeof makeStyles>;

/** Medidas do phone.css (.p-top, .p-item, .p-search, .p-chip...); k = tamanho do texto da lista. */
function makeStyles(c: Palette, k: number) {
  return StyleSheet.create({
    root: { flex: 1, backgroundColor: c.bg },
    top: { flexDirection: "row", alignItems: "center", gap: 4, minHeight: 56, paddingBottom: 6, paddingLeft: 16, paddingRight: 8, borderBottomWidth: 1, borderColor: c.line, backgroundColor: c.bg },
    mark: { width: 30, height: 30, borderRadius: 8, marginRight: 8 },
    topMain: { flex: 1, minWidth: 0 },
    title: { color: c.ink, fontSize: 20, fontWeight: "700", letterSpacing: -0.2 },
    sub: { flexDirection: "row", alignItems: "center", gap: 6 },
    subText: { color: c.muted, fontSize: 13, flexShrink: 1 },
    dot: { width: 8, height: 8, borderRadius: 4, backgroundColor: c.faint },
    iconBtn: base.iconBtn,
    badge: { position: "absolute", top: 4, right: 2, minWidth: 18, height: 18, borderRadius: 9, backgroundColor: c.brand, alignItems: "center", justifyContent: "center", paddingHorizontal: 4 },
    badgeText: { color: c.brandInk, fontSize: 11, fontWeight: "700" },
    banner: { paddingVertical: 8, paddingHorizontal: 16, fontSize: 13, backgroundColor: c.surface, color: c.muted, borderBottomWidth: 1, borderColor: c.line },
    bannerBox: { paddingVertical: 8, paddingHorizontal: 16, gap: 4, backgroundColor: c.surface, borderBottomWidth: 1, borderColor: c.line },
    bannerText: { fontSize: 13, color: c.muted },
    bannerBad: { backgroundColor: c.recSoft, color: c.ink },
    find: { paddingTop: 10, paddingHorizontal: 12, paddingBottom: 4, borderBottomWidth: 1, borderColor: c.line },
    search: { flexDirection: "row", alignItems: "center", gap: 8, height: 44, paddingLeft: 12, paddingRight: 6, borderRadius: 14, backgroundColor: c.surface, borderWidth: 1, borderColor: c.line },
    searchInput: { flex: 1, minWidth: 0, fontSize: 16, color: c.ink, paddingVertical: 0 },
    clear: { width: 36, height: 36, alignItems: "center", justifyContent: "center" },
    chips: { gap: 6, paddingTop: 10, paddingBottom: 6 },
    kindChip: { height: 34, paddingHorizontal: 14, borderRadius: 17, backgroundColor: c.surface, borderWidth: 1, borderColor: c.line, justifyContent: "center" },
    kindChipText: { color: c.ink, fontSize: 14, fontWeight: "600" },
    list: { flex: 1 },
    group: { paddingTop: 18, paddingHorizontal: 16, paddingBottom: 6, fontSize: 13 * k, fontWeight: "600", color: c.muted },
    item: { flexDirection: "row", alignItems: "center", gap: 12, paddingVertical: 12, paddingHorizontal: 16, minHeight: 64 * k },
    itemWait: { backgroundColor: c.waitSoft, borderLeftWidth: 4, borderLeftColor: c.wait, paddingLeft: 12 },
    sep: { height: 1, backgroundColor: c.line, marginLeft: 16 },
    itemBody: { flex: 1, minWidth: 0 },
    itemName: { color: c.ink, fontSize: 17 * k, fontWeight: "600" },
    chip: { color: "#fff", fontSize: 11 * k, fontWeight: "700", overflow: "hidden", borderRadius: 5 },
    itemMeta: { color: c.muted, fontSize: 13 * k },
    itemWhen: { color: c.wait, fontSize: 13 * k, fontVariant: ["tabular-nums"] },
    empty: { paddingVertical: 48, paddingHorizontal: 28, alignItems: "center", gap: 6 },
    emptyTitle: { color: c.ink, fontSize: 17, fontWeight: "700", textAlign: "center" },
    emptyText: { color: c.muted, fontSize: 15, textAlign: "center", lineHeight: 21 },
    link: { color: c.brand, fontSize: 15, fontWeight: "600", paddingVertical: 6 },
    scrim: { position: "absolute", top: 0, left: 0, right: 0, bottom: 0, backgroundColor: "#00000055" },
    menu: { position: "absolute", right: 8, width: 300, maxHeight: "80%", backgroundColor: c.surface, borderRadius: 14, borderWidth: 1, borderColor: c.line, paddingVertical: 6, overflow: "hidden" },
    menuRow: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", gap: 12, minHeight: 48, paddingHorizontal: 16 },
    menuPressed: { backgroundColor: c.surface2 },
    menuText: { color: c.ink, fontSize: 16 },
    menuHint: { color: c.muted, fontSize: 13, paddingHorizontal: 16, paddingTop: 10, paddingBottom: 6 },
    stepper: { flexDirection: "row", gap: 6 },
    stepBtn: { minWidth: 44, height: 36, borderRadius: 10, backgroundColor: c.surface2, alignItems: "center", justifyContent: "center" },
    off: { opacity: 0.4 },
    seg: { flexDirection: "row", marginHorizontal: 12, borderRadius: 10, backgroundColor: c.surface2, padding: 3, gap: 3 },
    segBtn: { flex: 1, height: 36, borderRadius: 8, alignItems: "center", justifyContent: "center" },
    segText: { color: c.ink, fontSize: 14, fontWeight: "600" },
    themes: { flexDirection: "row", flexWrap: "wrap", gap: 6, paddingHorizontal: 12, paddingVertical: 10 },
    themeBtn: { flexDirection: "row", alignItems: "center", gap: 6, width: "48%", minHeight: 40, paddingHorizontal: 8, borderRadius: 10, borderWidth: 1, borderColor: c.line },
    swatch: { width: 22, height: 22, borderRadius: 6, borderWidth: 1, alignItems: "center", justifyContent: "center" },
    swatchDot: { width: 8, height: 8, borderRadius: 4 },
    themeText: { color: c.ink, fontSize: 13, flexShrink: 1 },
  });
}
