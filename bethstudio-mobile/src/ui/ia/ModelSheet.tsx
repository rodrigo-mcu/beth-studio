import Ionicons from "@expo/vector-icons/Ionicons";
import { Pressable, Text, View } from "react-native";
import type { Choice } from "@/ia/directory";
import { dateText, priceText, spendText } from "@/ia/texts";
import type { Catalog } from "@/ia/types";
import type { ChatStyles } from "../chat/styles";
import type { Palette } from "../phoneColors";
import { Btn, Sheet } from "./Sheet";

interface Props {
  catalog: Catalog;
  chosen: Choice | null;
  onChoose: (c: Choice) => void;
  /** retira a permissão de uma empresa */
  onRevoke: (provider: string) => void;
  onClose: () => void;
  s: ChatStyles;
  c: Palette;
}

export function ModelSheet({ catalog, chosen, onChoose, onRevoke, onClose, s, c }: Props) {
  return (
    <Sheet title="Modelo" onClose={onClose} s={s} c={c} foot={<Btn label="Fechar" onPress={onClose} s={s} c={c} />}>
      <Text style={s.small}>{`${spendText(catalog.gasto)}. Ao chegar no limite, nada é enviado. O limite muda só no PC.`}</Text>
      {catalog.provedores.map((p) => (
        <View key={p.id} style={{ gap: 6 }}>
          <Text style={[s.cardTitle, { paddingHorizontal: 0, marginTop: 6 }]} accessibilityRole="header">
            {p.nome}
          </Text>
          <Text style={s.small}>{`Chave de API. O provedor não informa o saldo: veja em ${p.gasto_em}.`}</Text>
          {p.modelos.map((m) => {
            const on = chosen?.provider.id === p.id && chosen.model.id === m.id;
            return (
              <Pressable key={m.id} style={[s.opt, { marginBottom: 0 }, on && { borderColor: c.brand }]} onPress={() => onChoose({ provider: p, model: m })} accessibilityRole="radio" accessibilityState={{ selected: on }} accessibilityLabel={`${m.nome}, ${priceText(m)}`}>
                <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
                  <View style={{ flex: 1 }}>
                    <Text style={s.optText}>{m.nome}</Text>
                    <Text style={s.small}>{priceText(m)}</Text>
                  </View>
                  {on && <Ionicons name="checkmark" size={20} color={c.brand} />}
                </View>
              </Pressable>
            );
          })}
          {p.consentimento && (
            <Pressable style={s.link} onPress={() => onRevoke(p.id)} accessibilityRole="button">
              <Text style={s.linkLabel}>{`Retirar a permissão para ${p.nome}`}</Text>
            </Pressable>
          )}
        </View>
      ))}
      {catalog.indisponiveis.map((p) => (
        <Text key={p.id} style={s.small}>{`${p.nome}: ${p.motivo}`}</Text>
      ))}
      <Text style={s.small}>{`Preço por 1 milhão de tokens, conferido em ${dateText(catalog.precos_em)}. O valor é uma estimativa; quem manda é a fatura do provedor. Assinaturas como Claude Pro ou ChatGPT Plus não servem aqui: os provedores só permitem chave de API.`}</Text>
    </Sheet>
  );
}
