import Ionicons from "@expo/vector-icons/Ionicons";
import { useFocusEffect } from "expo-router";
import { StatusBar } from "expo-status-bar";
import { useCallback, useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { ActivityIndicator, Alert, AppState, FlatList, Modal, Pressable, RefreshControl, Text, TextInput, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { acceptedText, spendText, whenText } from "@/ia/texts";
import type { Summary } from "@/ia/types";
import { RenameSheet } from "./RenameSheet";
import { useIa, useLook, type Ia } from "./useIa";

// Lista das conversas com IA guardadas no PC (src/ia/directory.ts).

interface Props {
  host: string;
  onBack: () => void;
  onOpen: (id: string) => void;
  onNew: () => void;
}

export function IaListScreen(p: Props) {
  const ia = useIa(p.host);
  const { c } = useLook();
  if (!ia) return <View style={{ flex: 1, backgroundColor: c.bg }} />;
  return <Screen {...p} ia={ia} />;
}

function Screen({ onBack, onOpen, onNew, ia }: Props & { ia: Ia }) {
  const insets = useSafeAreaInsets();
  const { s, c, k } = useLook();
  const { dir, local } = ia;
  const d = useSyncExternalStore(dir.subscribe, dir.getSnapshot);
  const keep = useSyncExternalStore(local.subscribe, () => local.keep);
  const [now, setNow] = useState(() => Date.now());
  useFocusEffect(
    useCallback(() => {
      const load = () => {
        setNow(Date.now());
        void dir.refresh();
      };
      load();
      const sub = AppState.addEventListener("change", (st) => {
        if (st === "active") load();
      });
      return () => sub.remove();
    }, [dir]),
  );

  const lost = d.state === "offline";
  useEffect(() => {
    if (!lost) return;
    const t = setInterval(() => {
      if (AppState.currentState === "active") void dir.refresh();
    }, 10_000);
    return () => clearInterval(t);
  }, [lost, dir]);

  const [query, setQuery] = useState("");
  const q = query.trim().toLocaleLowerCase();
  const items = useMemo(() => (q ? d.items.filter((x) => x.titulo.toLocaleLowerCase().includes(q)) : d.items), [d.items, q]);
  const [menu, setMenu] = useState(false);
  const [target, setTarget] = useState<Summary | null>(null);
  const [renaming, setRenaming] = useState<Summary | null>(null);
  const say = (title: string) => (err: string | null) => {
    if (err) Alert.alert(title, err);
  };
  const remove = (x: Summary) =>
    Alert.alert("Apagar esta conversa?", `"${x.titulo}" some do PC e deste celular, sem volta. O provedor pode guardar o que já recebeu pelo prazo dele.`, [
      { text: "Cancelar", style: "cancel" },
      { text: "Apagar", style: "destructive", onPress: () => void dir.remove(x.id).then(say("Não deu para apagar")) },
    ]);

  const banner =
    d.state === "offline"
      ? "Sem conexão com o PC. Aparecem só as conversas guardadas neste celular."
      : d.state === "off"
        ? "A conversa com IA está desligada no PC. Ligue em Configurações → Celular → Conversa com IA no app. Até lá, você só pode ler e apagar."
        : d.message;
  const ready = d.state === "ok" && !!d.catalog?.provedores.length;
  const noKey = d.state === "ok" && !ready;

  return (
    <View style={[s.root, { paddingLeft: insets.left, paddingRight: insets.right }]}>
      <StatusBar style={c.dark ? "light" : "dark"} />
      <View style={[s.top, { paddingTop: insets.top + 6 }]}>
        <Pressable style={s.iconBtn} onPress={onBack} accessibilityRole="button" accessibilityLabel="Voltar para os terminais">
          <Ionicons name="chevron-back" size={26} color={c.muted} />
        </Pressable>
        <View style={s.topMain}>
          <Text style={s.title} numberOfLines={1}>
            Conversa com IA
          </Text>
          <Text style={s.subText} numberOfLines={1}>
            {d.catalog?.ligado ? spendText(d.catalog.gasto) : "Guardada no seu PC"}
          </Text>
        </View>
        <Pressable style={[s.iconBtn, !ready && s.off]} disabled={!ready} onPress={onNew} accessibilityRole="button" accessibilityLabel="Nova conversa">
          <Ionicons name="add" size={26} color={c.muted} />
        </Pressable>
        <Pressable style={s.iconBtn} onPress={() => setMenu(true)} accessibilityRole="button" accessibilityLabel="Mais opções">
          <Ionicons name="ellipsis-vertical" size={20} color={c.muted} />
        </Pressable>
      </View>
      {banner && (
        <View style={[s.banner, d.state !== "offline" && s.bannerBad]} accessibilityRole="alert">
          <Text style={[s.bannerText, { color: c.ink }]}>{banner}</Text>
        </View>
      )}
      {d.items.length > 5 && <TextInput style={[s.field, { margin: 10 }]} value={query} onChangeText={setQuery} placeholder="Procurar pelo título" placeholderTextColor={c.faint} accessibilityLabel="Procurar conversa" autoCorrect={false} keyboardAppearance={c.dark ? "dark" : "light"} />}
      <FlatList
        data={items}
        keyExtractor={(x) => x.id}
        keyboardShouldPersistTaps="handled"
        contentContainerStyle={{ flexGrow: 1, paddingBottom: insets.bottom + 12 }}
        refreshControl={<RefreshControl refreshing={d.busy && d.items.length > 0} onRefresh={() => void dir.refresh()} tintColor={c.muted} colors={[c.brand]} progressBackgroundColor={c.surface} />}
        onEndReached={() => void dir.loadMore()}
        ItemSeparatorComponent={() => <View style={{ height: 1, backgroundColor: c.line, marginLeft: 16 }} />}
        renderItem={({ item: x }) => (
          <Pressable
            style={({ pressed }) => [{ paddingVertical: 12, paddingHorizontal: 16, gap: 2, minHeight: 64 * k }, pressed && { backgroundColor: c.surface }]}
            onPress={() => onOpen(x.id)}
            onLongPress={() => setTarget(x)}
            accessibilityRole="button"
            accessibilityActions={[{ name: "longpress", label: "Renomear ou apagar" }]}
            onAccessibilityAction={() => setTarget(x)}
          >
            <View style={{ flexDirection: "row", gap: 10 }}>
              <Text style={{ flex: 1, color: c.ink, fontSize: 17 * k, fontWeight: "600" }} numberOfLines={1}>
                {x.titulo}
              </Text>
              <Text style={s.small}>{x.respondendo ? "respondendo…" : whenText(x.atualizada, now)}</Text>
            </View>
            <Text style={s.small} numberOfLines={1}>
              {x.trecho}
            </Text>
            <Text style={[s.small, { color: c.faint }]} numberOfLines={1}>
              {d.catalog?.provedores.flatMap((p) => p.modelos).find((m) => m.id === x.modelo)?.nome ?? x.modelo}
            </Text>
          </Pressable>
        )}
        ListEmptyComponent={
          <View style={s.empty}>
            {d.state === "loading" && <ActivityIndicator color={c.muted} />}
            <Text style={s.emptyText}>
              {d.state === "loading"
                ? "Buscando as conversas…"
                : q
                  ? "Nenhuma conversa com esse título."
                  : noKey
                    ? `Para conversar, entre na sua conta no Claude Code ou no Codex do PC, ou cadastre no PC uma chave de API de ${acceptedText(d.catalog)}, em Configurações → Provedores de IA.`
                    : ready
                      ? "Nenhuma conversa ainda."
                      : "Nenhuma conversa para mostrar."}
            </Text>
            {noKey && d.catalog?.indisponiveis.map((p) => <Text key={p.id} style={s.small}>{`${p.nome}: ${p.motivo}`}</Text>)}
            {ready && !q && (
              <Pressable style={[s.btn, s.brand]} onPress={onNew} accessibilityRole="button">
                <Text style={[s.btnText, { color: c.brandInk }]}>Nova conversa</Text>
              </Pressable>
            )}
          </View>
        }
      />
      <Modal visible={menu || !!target} transparent animationType="fade" onRequestClose={() => (setMenu(false), setTarget(null))}>
        <Pressable style={s.scrim} onPress={() => (setMenu(false), setTarget(null))} accessibilityLabel="Fechar o menu" />
        <View style={[s.menu, { top: insets.top + 52 }]} accessibilityViewIsModal>
          {target ? (
            <>
              <Text style={[s.small, { paddingHorizontal: 16, paddingVertical: 8 }]} numberOfLines={1}>
                {target.titulo}
              </Text>
              <Pressable style={s.menuRow} onPress={() => (setRenaming(target), setTarget(null))} accessibilityRole="button">
                <Text style={s.menuText}>Renomear</Text>
                <Ionicons name="create-outline" size={18} color={c.muted} />
              </Pressable>
              <Pressable style={s.menuRow} onPress={() => (setTarget(null), remove(target))} accessibilityRole="button">
                <Text style={[s.menuText, { color: c.rec }]}>Apagar</Text>
                <Ionicons name="trash-outline" size={18} color={c.rec} />
              </Pressable>
            </>
          ) : (
            <>
              <Pressable style={s.menuRow} onPress={() => local.setKeep(!keep)} accessibilityRole="switch" accessibilityState={{ checked: keep }} accessibilityLabel="Guardar neste celular">
                <Text style={s.menuText}>Guardar neste celular</Text>
                <Ionicons name={keep ? "checkbox" : "square-outline"} size={22} color={keep ? c.brand : c.muted} />
              </Pressable>
              <Text style={[s.small, { paddingHorizontal: 16, paddingBottom: 10 }]}>{keep ? "Cópia das 50 conversas mais recentes, para ler sem o PC." : "As conversas ficam só no PC. O rascunho continua aqui até você enviar."}</Text>
            </>
          )}
        </View>
      </Modal>
      {renaming && (
        <RenameSheet
          title={renaming.titulo}
          onSave={(t) => {
            void dir.rename(renaming.id, t).then(say("Não deu para renomear"));
            setRenaming(null);
          }}
          onClose={() => setRenaming(null)}
          s={s}
          c={c}
        />
      )}
    </View>
  );
}
