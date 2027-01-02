import Ionicons from "@expo/vector-icons/Ionicons";
import { useState } from "react";
import { Pressable, Text, TextInput, View } from "react-native";
import { outOf, type Choice } from "@/ia/directory";
import { dateText, findModels, priceText, spendText } from "@/ia/texts";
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

/** Quantos modelos de cada origem aparecem de uma vez; o resto, pela busca. */
const SHOWN = 12;

export function ModelSheet({ catalog, chosen, onChoose, onRevoke, onClose, s, c }: Props) {
  const [query, setQuery] = useState("");
  // sem cota, a origem vem nas duas listas: aqui só aparece com o motivo
  const usable = catalog.provedores.filter((p) => !outOf(catalog, p.id));
  const keyed = usable.some((p) => !p.tipo);
  const total = usable.reduce((n, p) => n + p.modelos.length + (p.mais_modelos ?? 0), 0);
  const groups = usable.map((p) => ({ p, found: findModels(p.modelos, query) })).filter((g) => g.found.length > 0);
  return (
    <Sheet title="Modelo" onClose={onClose} s={s} c={c} foot={<Btn label="Fechar" onPress={onClose} s={s} c={c} />}>
      {total > SHOWN && <TextInput style={[s.field, { margin: 0 }]} value={query} onChangeText={setQuery} placeholder="Procurar modelo" placeholderTextColor={c.faint} accessibilityLabel="Procurar modelo" autoCorrect={false} autoCapitalize="none" keyboardAppearance={c.dark ? "dark" : "light"} />}
      {groups.length === 0 && query.trim() !== "" && <Text style={s.small}>Nenhum modelo com esse nome.</Text>}
      {groups.map(({ p, found }) => {
        const extra = found.length - SHOWN + (query.trim() ? 0 : (p.mais_modelos ?? 0));
        return (
          <View key={p.id} style={{ gap: 6 }}>
            <Text style={[s.cardTitle, { paddingHorizontal: 0, marginTop: 6 }]} accessibilityRole="header">
              {p.nome}
            </Text>
            <Text style={s.small}>{p.uso ?? `Chave de API. O provedor não informa o saldo: veja em ${p.gasto_em}.`}</Text>
            {found.slice(0, SHOWN).map((m) => {
              const on = chosen?.provider.id === p.id && chosen.model.id === m.id;
              const price = p.tipo ? null : priceText(m);
              return (
                <Pressable key={m.id} style={[s.opt, { marginBottom: 0 }, on && { borderColor: c.brand }]} onPress={() => onChoose({ provider: p, model: m })} accessibilityRole="radio" accessibilityState={{ selected: on }} accessibilityLabel={price ? `${m.nome}, ${price}` : `${m.nome}, ${p.nome}`}>
                  <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
                    <View style={{ flex: 1 }}>
                      <Text style={s.optText}>{m.nome}</Text>
                      {price && <Text style={s.small}>{price}</Text>}
                    </View>
                    {on && <Ionicons name="checkmark" size={20} color={c.brand} />}
                  </View>
                </Pressable>
              );
            })}
            {extra > 0 && <Text style={s.small}>{`Mais ${extra}: procure pelo nome.`}</Text>}
            {p.consentimento && (
              <Pressable style={s.link} onPress={() => onRevoke(p.id)} accessibilityRole="button">
                <Text style={s.linkLabel}>{`Retirar a permissão para ${p.nome}`}</Text>
              </Pressable>
            )}
          </View>
        );
      })}
      {catalog.indisponiveis.map((p) => (
        <Text key={p.id} style={s.small}>{`${p.nome}: ${p.motivo}`}</Text>
      ))}
      {keyed && <Text style={s.small}>{`Com chave de API: ${spendText(catalog.gasto)}. Ao chegar no limite, nada é enviado; ele muda só no PC. Preço por 1 milhão de tokens, conferido em ${dateText(catalog.precos_em)}. O valor é uma estimativa; quem manda é a fatura do provedor.`}</Text>}
    </Sheet>
  );
}
