import * as Clipboard from "expo-clipboard";
import { memo, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Linking, Pressable, ScrollView, Text, View } from "react-native";
import { codeChunks, parseMarkdown, type Block, type Inline } from "@/chat/markdown";
import { chatTexts } from "@/chat/texts";
import type { ChatStyles } from "./styles";

/** Copia e diz que copiou por um instante. */
export function useCopy(): [boolean, (text: string) => void] {
  const [done, setDone] = useState(false);
  const t = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(
    () => () => {
      if (t.current) clearTimeout(t.current);
    },
    [],
  );
  const copy = (text: string) =>
    void Clipboard.setStringAsync(text).then(() => {
      setDone(true);
      if (t.current) clearTimeout(t.current);
      t.current = setTimeout(() => setDone(false), 1400);
    });
  return [done, copy];
}

function inline(nodes: Inline[], s: ChatStyles): ReactNode {
  return nodes.map((n, i) => {
    switch (n.t) {
      case "text":
        return n.text;
      case "code":
        return (
          <Text key={i} style={s.code}>
            {n.text}
          </Text>
        );
      case "bold":
        return (
          <Text key={i} style={{ fontWeight: "700" }}>
            {inline(n.children, s)}
          </Text>
        );
      case "italic":
        return (
          <Text key={i} style={{ fontStyle: "italic" }}>
            {inline(n.children, s)}
          </Text>
        );
      case "strike":
        return (
          <Text key={i} style={{ textDecorationLine: "line-through" }}>
            {inline(n.children, s)}
          </Text>
        );
      case "link":
        return (
          <Text key={i} style={s.linkText} accessibilityRole="link" onPress={() => void Linking.openURL(n.url).catch(() => undefined)}>
            {inline(n.children, s)}
          </Text>
        );
    }
  });
}

function CodeBlock({ lang, text, s }: { lang: string; text: string; s: ChatStyles }) {
  const [done, copy] = useCopy();
  return (
    <View style={s.codeBox}>
      <View style={s.codeBar}>
        <Text style={s.codeLang}>{lang || "código"}</Text>
        <Pressable style={s.codeCopy} onPress={() => copy(text)} hitSlop={4} accessibilityRole="button" accessibilityLabel={done ? chatTexts().copied : chatTexts().copyCode}>
          <Text style={s.linkLabel}>{done ? chatTexts().copied : chatTexts().copy}</Text>
        </Pressable>
      </View>
      <Wide text={text} s={s} />
    </View>
  );
}

function Wide({ text, s }: { text: string; s: ChatStyles }) {
  return (
    <ScrollView horizontal nestedScrollEnabled style={s.wide} contentContainerStyle={s.codeBody}>
      <View>
        {codeChunks(text).map((t, i) => (
          <Text key={i} style={s.codeText} selectable>
            {t}
          </Text>
        ))}
      </View>
    </ScrollView>
  );
}

function renderBlock(b: Block, i: number, s: ChatStyles, k: number): ReactNode {
  switch (b.t) {
    case "p":
      return (
        <Text key={i} style={s.text} selectable>
          {inline(b.children, s)}
        </Text>
      );
    case "h": {
      const size = [21, 19, 17.5, 16.5, 16, 15.5][b.level - 1]! * k;
      return (
        <Text key={i} style={[s.h, { fontSize: size, lineHeight: size * 1.35 }]} selectable accessibilityRole="header">
          {inline(b.children, s)}
        </Text>
      );
    }
    case "item":
      return (
        <View key={i} style={[s.item, { paddingLeft: 4 + b.depth * 16 }]}>
          <Text style={s.text}>{b.mark}</Text>
          <Text style={[s.text, s.itemText]} selectable>
            {inline(b.children, s)}
          </Text>
        </View>
      );
    case "code":
      return <CodeBlock key={i} lang={b.lang} text={b.text} s={s} />;
    case "table":
      return (
        <View key={i} style={s.codeBox}>
          <Wide text={b.text} s={s} />
        </View>
      );
    case "quote":
      return (
        <View key={i} style={s.quote}>
          {b.blocks.map((x, j) => renderBlock(x, j, s, k))}
        </View>
      );
    case "hr":
      return <View key={i} style={s.hr} />;
  }
}

/** Resposta do agente. Só refaz quando o texto (ou o tema e o tamanho) muda. */
export const MarkdownView = memo(function MarkdownView({ text, s, k }: { text: string; s: ChatStyles; k: number }) {
  const blocks = useMemo(() => parseMarkdown(text), [text]);
  return <View style={{ gap: 7 * k }}>{blocks.map((b, i) => renderBlock(b, i, s, k))}</View>;
});
