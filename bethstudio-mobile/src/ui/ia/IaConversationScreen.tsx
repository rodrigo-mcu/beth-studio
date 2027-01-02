import Ionicons from "@expo/vector-icons/Ionicons";
import { addNetworkStateListener } from "expo-network";
import { randomUUID } from "expo-crypto";
import { useFocusEffect } from "expo-router";
import { StatusBar } from "expo-status-bar";
import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { ActivityIndicator, Alert, AppState, FlatList, Keyboard, KeyboardAvoidingView, Modal, Platform, Pressable, Text, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { IaConversation } from "@/ia/conversation";
import { choose, outOf, type Choice } from "@/ia/directory";
import { acceptedText, askView, paidBy, sessionLabel, spendText } from "@/ia/texts";
import type { Message } from "@/ia/types";
import { deviceLang } from "@/i18n/lang";
import { PermissionCard } from "../chat/PermissionCard";
import { ConsentSheet } from "./ConsentSheet";
import { IaComposer } from "./IaComposer";
import { IaRow } from "./IaRows";
import { ModelSheet } from "./ModelSheet";
import { RenameSheet } from "./RenameSheet";
import { ReportSheet } from "./ReportSheet";
import { useIa, useLook, type Ia } from "./useIa";

// Uma conversa com IA. O topo sempre diz qual empresa recebe o texto; nada sai antes da permissão dela.

interface Props {
  host: string;
  id: string;
  onBack: () => void;
}

const timers = { set: (fn: () => void, ms: number) => setTimeout(fn, ms), clear: (h: unknown) => clearTimeout(h as ReturnType<typeof setTimeout>) };

export function IaConversationScreen(p: Props) {
  const ia = useIa(p.host);
  const { c } = useLook();
  if (!ia) return <View style={{ flex: 1, backgroundColor: c.bg }} />;
  return <Screen key={p.id} {...p} ia={ia} />;
}

function Screen({ id, onBack, ia }: Props & { ia: Ia }) {
  const insets = useSafeAreaInsets();
  const { s, c, k } = useLook();
  const { dir, local } = ia;
  const [chat] = useState(() => new IaConversation({ id, api: ia.api, local, timers, newId: randomUUID, now: Date.now, onSettled: () => void dir.loadCatalog() }));
  const snap = useSyncExternalStore(chat.subscribe, chat.getSnapshot);
  const d = useSyncExternalStore(dir.subscribe, dir.getSnapshot);
  const draft = useSyncExternalStore(local.drafts.subscribe, () => local.drafts.get(id));
  const { conv } = snap;

  // --- pedidos só com a tela à vista e o app na frente; a resposta continua no PC
  const [focused, setFocused] = useState(false);
  useFocusEffect(
    useCallback(() => {
      setFocused(true);
      const apply = (st: string) => {
        if (st === "background") chat.stop();
        else {
          chat.start();
          void dir.loadCatalog();
        }
      };
      apply(AppState.currentState);
      const sub = AppState.addEventListener("change", apply);
      return () => {
        sub.remove();
        chat.stop();
        setFocused(false);
      };
    }, [chat, dir]),
  );
  const [online, setOnline] = useState(true);
  useEffect(() => {
    const net = addNetworkStateListener((e) => {
      const on = e.isConnected !== false && e.isInternetReachable !== false;
      setOnline(on);
      if (on) chat.wake();
    });
    return () => net.remove();
  }, [chat]);

  // o PC voltou: relê provedores, limite e gasto
  const back = !snap.offline && d.state === "offline";
  useEffect(() => {
    if (back) void dir.loadCatalog();
  }, [back, dir]);

  // --- modelo
  const [picked, setPicked] = useState<{ provedor: string; modelo: string } | null>(null);
  // a origem da conversa acabou por enquanto: trocar de empresa é escolha da pessoa, não do app
  const out = picked ? null : outOf(d.catalog, conv?.provedor);
  const choice = out ? null : choose(d.catalog, picked, conv && { provedor: conv.provedor, modelo: conv.modelo }, local.model);
  const names = useMemo(() => new Map(d.catalog?.provedores.flatMap((p) => p.modelos.map((m) => [m.id, m.nome] as const)) ?? []), [d.catalog]);
  const [sheet, setSheet] = useState<"model" | "rename" | "menu" | null>(null);
  const [reporting, setReporting] = useState<Message | null>(null);
  /** o que fazer depois da permissão */
  const [asking, setAsking] = useState<{ choice: Choice; then: (x: Choice) => void } | null>(null);
  const [consentError, setConsentError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const list = useRef<FlatList<Message>>(null);
  const toEnd = () => list.current?.scrollToOffset({ offset: 0, animated: false });

  const openModels = () => {
    setSheet("model");
    void dir.loadAllModels();
  };

  /** Toda chamada passa por aqui: sem a permissão desta empresa, pergunta antes. */
  const withConsent = (then: (x: Choice) => void) => {
    if (!choice) return openModels();
    if (choice.provider.consentimento) return then(choice);
    setConsentError(null);
    setAsking({ choice, then });
  };
  const allow = async () => {
    if (!asking) return;
    setBusy(true);
    const err = await dir.consent(asking.choice.provider.id, true);
    setBusy(false);
    setConsentError(err);
    if (err) return;
    setAsking(null);
    asking.then(asking.choice);
  };
  const send = () =>
    withConsent((x) => {
      void chat.send(x.provider.id, x.model.id);
      toEnd();
    });
  const redo = useRef<() => void>(() => undefined);
  useEffect(() => {
    redo.current = () => withConsent((x) => void chat.redo(x.provider.id, x.model.id));
  });
  const onRedo = useCallback(() => redo.current(), []);

  const pick = (x: Choice) => {
    const go = () => {
      setPicked({ provedor: x.provider.id, modelo: x.model.id });
      setSheet(null);
    };
    // trocar de empresa manda o histórico a mais uma
    if (!conv?.mensagens.length || x.provider.id === (choice?.provider.id ?? conv.provedor)) return go();
    Alert.alert(`Trocar para ${x.provider.nome}?`, `No próximo envio, a conversa inteira também vai para ${x.provider.empresa}.`, [
      { text: "Cancelar", style: "cancel" },
      { text: "Trocar", onPress: go },
    ]);
  };
  const revoke = (provider: string) =>
    void dir.consent(provider, false).then((err) => {
      if (err) Alert.alert("A permissão continua valendo", err);
    });

  const remove = () =>
    Alert.alert("Apagar esta conversa?", "Ela some do PC e deste celular, sem volta. O provedor pode guardar o que já recebeu pelo prazo dele.", [
      { text: "Cancelar", style: "cancel" },
      { text: "Apagar", style: "destructive", onPress: () => void chat.remove().then((ok) => ok && onBack()) },
    ]);

  // --- teclado
  const [keyboard, setKeyboard] = useState(0);
  useEffect(() => {
    const ios = Platform.OS === "ios";
    const show = Keyboard.addListener(ios ? "keyboardWillShow" : "keyboardDidShow", (e) => setKeyboard(e.endCoordinates.height));
    const hide = Keyboard.addListener(ios ? "keyboardWillHide" : "keyboardDidHide", () => setKeyboard(0));
    return () => {
      show.remove();
      hide.remove();
    };
  }, []);

  const data = useMemo(() => [...(conv?.mensagens ?? [])].reverse(), [conv]);
  const can = chat.ready() && d.state === "ok" && !!choice;
  const renderItem = useCallback(
    ({ item, index }: { item: Message; index: number }) => (
      <IaRow m={item} model={names.get(item.modelo ?? "") ?? item.modelo ?? ""} last={index === 0} live={snap.reply === item.id && !snap.offline} using={snap.reply === item.id ? snap.using : ""} canRedo={can} onRedo={onRedo} onReport={setReporting} s={s} c={c} k={k} />
    ),
    [names, snap.reply, snap.offline, snap.using, can, onRedo, s, c, k],
  );

  const ask = snap.asks[0];
  const card = {
    permission: ask ? askView(ask) : null,
    perm: snap.perm,
    canAnswer: snap.perm.phase === "ready" && !snap.offline,
    conn: snap.offline ? ("offline" as const) : ("open" as const),
  };

  const pcMessage = d.state === "off" ? "A conversa com IA está desligada no PC. Ligue em Configurações → Celular, no Beth Studio." : d.state === "old" || d.state === "error" ? d.message : null;
  const noKey = d.state !== "ok" || choice ? null : out ? `${out.nome}: ${out.motivo}${d.catalog?.provedores.length ? " Para continuar já, toque no nome do modelo e escolha outro." : ""}` : `Entre na sua conta no Claude Code ou no Codex do PC, ou cadastre no PC uma chave de API de ${acceptedText(d.catalog)}, em Configurações → Provedores de IA.`;
  const offline = snap.offline || d.state === "offline";
  const limit = snap.refused?.code === "limite" && d.catalog ? ` ${spendText(d.catalog.gasto)}.` : "";

  return (
    <KeyboardAvoidingView behavior="padding" style={[s.root, { paddingLeft: insets.left, paddingRight: insets.right }]}>
      <StatusBar style={c.dark ? "light" : "dark"} />
      <View style={[s.top, { paddingTop: insets.top + 6 }]}>
        <Pressable style={s.iconBtn} onPress={onBack} accessibilityRole="button" accessibilityLabel="Voltar para as conversas">
          <Ionicons name="chevron-back" size={26} color={c.muted} />
        </Pressable>
        <Pressable style={s.topMain} disabled={!d.catalog?.ligado} onPress={openModels} accessibilityRole="button" accessibilityHint="Abre a escolha do modelo">
          <Text style={s.title} numberOfLines={1}>
            {conv?.titulo || "Nova conversa"}
          </Text>
          <View style={s.sub}>
            <Text style={s.subText} numberOfLines={1}>
              {choice ? [choice.model.nome, choice.provider.nome, paidBy(choice.provider)].filter(Boolean).join(" · ") : "Escolher o modelo"}
            </Text>
            <Ionicons name="chevron-down" size={14} color={c.muted} />
          </View>
        </Pressable>
        {conv && (
          <Pressable style={s.iconBtn} onPress={() => setSheet("menu")} accessibilityRole="button" accessibilityLabel="Mais opções">
            <Ionicons name="ellipsis-vertical" size={20} color={c.muted} />
          </Pressable>
        )}
      </View>

      {offline && (
        <View style={s.banner} accessibilityRole="alert">
          <Text style={s.bannerText}>{conv ? "Sem conexão com o PC. Você pode ler e escrever; o envio espera o PC voltar." : "Sem conexão com o PC. Confira se ele está ligado e com internet."}</Text>
        </View>
      )}
      {(pcMessage || noKey) && (
        <View style={[s.banner, s.bannerBad]} accessibilityRole="alert">
          <Text style={[s.bannerText, { color: c.ink }]}>{pcMessage ?? noKey}</Text>
        </View>
      )}
      {snap.nearFull && (
        <View style={s.banner}>
          <Text style={s.bannerText}>Esta conversa está ficando grande: cada envio custa mais. Considere começar uma nova.</Text>
        </View>
      )}

      <View style={s.fill}>
        {snap.gone || data.length === 0 ? (
          <View style={s.empty}>
            {!snap.loaded && !offline && !snap.gone && <ActivityIndicator color={c.muted} />}
            <Text style={s.emptyText}>{snap.gone ? "Esta conversa foi apagada." : snap.loaded ? "Escreva a primeira mensagem. A conversa fica guardada no seu PC." : offline ? "Esta conversa não está guardada neste celular." : "Carregando…"}</Text>
          </View>
        ) : (
          <FlatList
            ref={list}
            inverted
            data={data}
            keyExtractor={(m) => m.id}
            renderItem={renderItem}
            contentContainerStyle={s.listContent}
            // lendo mais acima, o texto que chega embaixo não empurra a tela
            maintainVisibleContentPosition={{ minIndexForVisible: 0, autoscrollToTopThreshold: 60 }}
            keyboardShouldPersistTaps="handled"
            keyboardDismissMode={Platform.OS === "ios" ? "interactive" : "none"}
            initialNumToRender={12}
          />
        )}
      </View>

      {snap.pending && (
        <View style={[s.review, !snap.sending && { backgroundColor: c.waitSoft }]} accessibilityLiveRegion="polite">
          <Text style={s.reviewText}>{snap.sending ? "Enviando…" : "O PC não confirmou este envio."}</Text>
          {snap.pending.texto !== "" && (
            <Text style={s.small} numberOfLines={3}>
              {snap.pending.texto}
            </Text>
          )}
          {!snap.sending && (
            <View style={s.acts}>
              <Pressable style={s.link} onPress={() => void chat.resend()} accessibilityRole="button">
                <Text style={s.linkLabel}>Enviar de novo</Text>
              </Pressable>
              <Pressable style={s.link} onPress={() => void chat.unsend()} accessibilityRole="button">
                <Text style={s.linkLabel}>{snap.pending.texto ? "Voltar para o campo" : "Desistir"}</Text>
              </Pressable>
            </View>
          )}
        </View>
      )}
      {snap.refused && (
        <Pressable onPress={chat.dismiss} accessibilityRole="button" accessibilityHint="Toque para fechar o aviso">
          <Text style={[s.note, s.noteErr, { marginBottom: 8 }]} accessibilityRole="alert">
            {snap.refused.message + limit}
          </Text>
        </Pressable>
      )}
      {!snap.gone && <PermissionCard chat={chat} snap={card} s={s} c={c} keyboard={keyboard} extra={ask?.sessao ? sessionLabel(deviceLang()) : undefined} />}
      {!snap.gone && (
        <IaComposer conv={id} drafts={local.drafts} active={focused} online={online} answering={!!snap.reply} canSend={can && draft.text.trim() !== ""} onSend={send} onStop={() => void chat.stopReply()} s={s} c={c} keyboard={keyboard} bottom={insets.bottom} />
      )}

      <Modal visible={sheet === "menu"} transparent animationType="fade" onRequestClose={() => setSheet(null)}>
        <Pressable style={s.scrim} onPress={() => setSheet(null)} accessibilityLabel="Fechar o menu" />
        <View style={[s.menu, { top: insets.top + 52 }]} accessibilityViewIsModal>
          <Pressable style={s.menuRow} onPress={() => setSheet("rename")} accessibilityRole="button">
            <Text style={s.menuText}>Renomear</Text>
            <Ionicons name="create-outline" size={18} color={c.muted} />
          </Pressable>
          <Pressable
            style={s.menuRow}
            onPress={() => {
              setSheet(null);
              remove();
            }}
            accessibilityRole="button"
          >
            <Text style={[s.menuText, { color: c.rec }]}>Apagar</Text>
            <Ionicons name="trash-outline" size={18} color={c.rec} />
          </Pressable>
        </View>
      </Modal>
      {sheet === "model" && d.catalog && <ModelSheet catalog={d.catalog} chosen={choice} onChoose={pick} onRevoke={revoke} onClose={() => setSheet(null)} s={s} c={c} />}
      {sheet === "rename" && (
        <RenameSheet
          title={conv?.titulo ?? ""}
          onSave={(t) => {
            setSheet(null);
            void chat.rename(t);
          }}
          onClose={() => setSheet(null)}
          s={s}
          c={c}
        />
      )}
      {asking && <ConsentSheet provider={asking.choice.provider} busy={busy} error={consentError} onAllow={() => void allow()} onClose={() => setAsking(null)} s={s} c={c} />}
      {reporting && (
        <ReportSheet
          message={reporting}
          onClose={() => setReporting(null)}
          onSent={() => {
            setReporting(null);
            Alert.alert("Denúncia enviada", "O trecho foi recebido. Obrigado.");
          }}
          s={s}
          c={c}
        />
      )}
    </KeyboardAvoidingView>
  );
}
